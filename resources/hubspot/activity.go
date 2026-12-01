package hubspot

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/hubspot/generated"
)

// HubSpot names object types by plural name or by object-type id.
var objectTypeAliases = map[string]string{
	"contacts": "contacts", "contact": "contacts", "0-1": "contacts",
	"companies": "companies", "company": "companies", "0-2": "companies",
	"deals": "deals", "deal": "deals", "0-3": "deals",
	"tickets": "tickets", "ticket": "tickets", "0-5": "tickets",
	"notes": "notes", "note": "notes", "0-46": "notes",
	"tasks": "tasks", "task": "tasks", "0-27": "tasks",
}

var objectTypeIDs = map[string]string{
	"contacts": "0-1", "companies": "0-2", "deals": "0-3", "tickets": "0-5", "notes": "0-46", "tasks": "0-27",
}

var singular = map[string]string{
	"contacts": "contact", "companies": "company", "deals": "deal", "tickets": "ticket", "notes": "note", "tasks": "task",
}

// defaultAssociationTypes are HubSpot's HUBSPOT_DEFINED default association
// type ids, keyed "from>to". Each direction has its own id.
var defaultAssociationTypes = map[string]int32{
	"contacts>companies": 279, "companies>contacts": 280,
	"deals>contacts": 3, "contacts>deals": 4,
	"deals>companies": 341, "companies>deals": 342,
	"tickets>contacts": 16, "contacts>tickets": 15,
	"tickets>companies": 339, "companies>tickets": 340,
	"deals>tickets": 27, "tickets>deals": 28,
	"notes>contacts": 202, "contacts>notes": 201,
	"notes>companies": 190, "companies>notes": 189,
	"notes>deals": 214, "deals>notes": 213,
	"notes>tickets": 228, "tickets>notes": 227,
	"tasks>contacts": 204, "contacts>tasks": 203,
	"tasks>companies": 192, "companies>tasks": 191,
	"tasks>deals": 216, "deals>tasks": 215,
	"tasks>tickets": 230, "tickets>tasks": 229,
}

// associationTarget finds the object type a default association type id
// points to from `from`.
func associationTarget(from string, typeID int32) (string, bool) {
	for key, id := range defaultAssociationTypes {
		if id == typeID && strings.HasPrefix(key, from+">") {
			return strings.TrimPrefix(key, from+">"), true
		}
	}
	return "", false
}

func normalizeObjectType(value string) (string, bool) {
	kind, ok := objectTypeAliases[strings.ToLower(value)]
	return kind, ok
}

func (s *server) objectExists(ctx context.Context, objectType, id string) (bool, error) {
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM objects WHERE object_type=? AND id=? AND archived=0`, objectType, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// associatedIDs returns the ids of toType objects associated with the object,
// reading the pair from either end.
func (s *server) associatedIDs(ctx context.Context, objectType, id, toType string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT to_id FROM associations WHERE from_type=? AND from_id=? AND to_type=?
		UNION
		SELECT from_id FROM associations WHERE to_type=? AND to_id=? AND from_type=?`,
		objectType, id, toType, objectType, id, toType)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var other string
		if err := rows.Scan(&other); err != nil {
			return nil, err
		}
		ids = append(ids, other)
	}
	sort.Strings(ids)
	return ids, rows.Err()
}

func (s *server) associate(ctx context.Context, fromType, fromID, toType, toID string) error {
	existing, err := s.associatedIDs(ctx, fromType, fromID, toType)
	if err != nil {
		return err
	}
	for _, id := range existing {
		if id == toID {
			return nil
		}
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO associations(from_type, from_id, to_type, to_id) VALUES(?, ?, ?, ?)`, fromType, fromID, toType, toID)
	return err
}

// withRequestedAssociations fills the v3 `associations` field for the object
// types named in ?associations=.
func (s *server) withRequestedAssociations(ctx context.Context, objectType string, object generated.SimplePublicObject, requested *[]string) (generated.SimplePublicObjectWithAssociations, error) {
	out := withAssociations(object)
	if requested == nil || len(*requested) == 0 {
		return out, nil
	}
	// HubSpot takes the list comma-separated as well as repeated.
	var names []string
	for _, value := range *requested {
		names = append(names, strings.Split(value, ",")...)
	}
	associations := map[string]generated.CollectionResponseAssociatedId{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		toType, ok := normalizeObjectType(name)
		if !ok {
			continue // HubSpot ignores unknown association types here
		}
		ids, err := s.associatedIDs(ctx, objectType, object.Id, toType)
		if err != nil {
			return out, err
		}
		if len(ids) == 0 {
			continue
		}
		results := make([]generated.AssociatedId, 0, len(ids))
		for _, id := range ids {
			results = append(results, generated.AssociatedId{Id: id, Type: singular[objectType] + "_to_" + singular[toType]})
		}
		associations[toType] = generated.CollectionResponseAssociatedId{Results: results}
	}
	if len(associations) > 0 {
		out.Associations = &associations
	}
	return out, nil
}

// createActivity creates a note or task. HubSpot requires hs_timestamp on
// both and rejects associations to objects that do not exist.
func (s *server) createActivity(ctx context.Context, objectType string, body *generated.SimplePublicObjectInputForCreate) (generated.SimplePublicObject, *apiError, error) {
	properties := propertiesFromCreate(body)
	if strings.TrimSpace(properties["hs_timestamp"]) == "" {
		return generated.SimplePublicObject{}, &apiError{http.StatusBadRequest, "VALIDATION_ERROR", "Property values were not valid: hs_timestamp is required"}, nil
	}
	if objectType == "tasks" && properties["hs_task_status"] == "" {
		properties["hs_task_status"] = "NOT_STARTED"
	}
	type link struct{ toType, toID string }
	var links []link
	if body != nil {
		for _, association := range body.Associations {
			if len(association.Types) == 0 {
				return generated.SimplePublicObject{}, &apiError{http.StatusBadRequest, "VALIDATION_ERROR", "association to " + association.To.Id + " names no association type"}, nil
			}
			toType, ok := associationTarget(objectType, association.Types[0].AssociationTypeId)
			if !ok {
				return generated.SimplePublicObject{}, &apiError{http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("association type id %d is not valid for %s", association.Types[0].AssociationTypeId, singular[objectType])}, nil
			}
			exists, err := s.objectExists(ctx, toType, association.To.Id)
			if err != nil {
				return generated.SimplePublicObject{}, nil, err
			}
			if !exists {
				return generated.SimplePublicObject{}, &apiError{http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("%s %s does not exist", singular[toType], association.To.Id)}, nil
			}
			links = append(links, link{toType, association.To.Id})
		}
	}
	object, err := s.createObject(ctx, objectType, properties)
	if err != nil {
		return generated.SimplePublicObject{}, nil, err
	}
	for _, l := range links {
		if err := s.associate(ctx, objectType, object.Id, l.toType, l.toID); err != nil {
			return generated.SimplePublicObject{}, nil, err
		}
	}
	return object, nil, nil
}

type apiError struct {
	status   int
	category string
	message  string
}

func (e *apiError) body() io.Reader {
	payload, _ := json.Marshal(map[string]any{"status": "error", "message": e.message, "category": e.category})
	return bytes.NewReader(payload)
}

func notFoundBody(message string) io.Reader {
	return (&apiError{http.StatusNotFound, "OBJECT_NOT_FOUND", message}).body()
}

// ---- notes ----------------------------------------------------------------

func (s *server) Getcrmv3objectsnotesGetPage(ctx context.Context, request generated.Getcrmv3objectsnotesGetPageRequestObject) (generated.Getcrmv3objectsnotesGetPageResponseObject, error) {
	page, err := s.listPageWithAssociations(ctx, "notes", request.Params.Archived, request.Params.Properties, request.Params.Associations)
	if err != nil {
		return nil, err
	}
	return generated.Getcrmv3objectsnotesGetPage200JSONResponse(page), nil
}

func (s *server) Postcrmv3objectsnotesCreate(ctx context.Context, request generated.Postcrmv3objectsnotesCreateRequestObject) (generated.Postcrmv3objectsnotesCreateResponseObject, error) {
	object, invalid, err := s.createActivity(ctx, "notes", request.Body)
	if err != nil {
		return nil, err
	}
	if invalid != nil {
		return generated.Postcrmv3objectsnotesCreatedefaultAsteriskResponse{Body: invalid.body(), StatusCode: invalid.status, ContentType: "application/json"}, nil
	}
	return generated.Postcrmv3objectsnotesCreate201JSONResponse{Body: object}, nil
}

func (s *server) Getcrmv3objectsnotesNoteIdGetById(ctx context.Context, request generated.Getcrmv3objectsnotesNoteIdGetByIdRequestObject) (generated.Getcrmv3objectsnotesNoteIdGetByIdResponseObject, error) {
	object, err := s.getObject(ctx, "notes", request.NoteId)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.Getcrmv3objectsnotesNoteIdGetByIddefaultAsteriskResponse{Body: notFoundBody("note not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := s.withRequestedAssociations(ctx, "notes", object, request.Params.Associations)
	if err != nil {
		return nil, err
	}
	return generated.Getcrmv3objectsnotesNoteIdGetById200JSONResponse(out), nil
}

// ---- tasks ----------------------------------------------------------------

func (s *server) Getcrmv3objectstasksGetPage(ctx context.Context, request generated.Getcrmv3objectstasksGetPageRequestObject) (generated.Getcrmv3objectstasksGetPageResponseObject, error) {
	page, err := s.listPageWithAssociations(ctx, "tasks", request.Params.Archived, request.Params.Properties, request.Params.Associations)
	if err != nil {
		return nil, err
	}
	return generated.Getcrmv3objectstasksGetPage200JSONResponse(page), nil
}

func (s *server) Postcrmv3objectstasksCreate(ctx context.Context, request generated.Postcrmv3objectstasksCreateRequestObject) (generated.Postcrmv3objectstasksCreateResponseObject, error) {
	object, invalid, err := s.createActivity(ctx, "tasks", request.Body)
	if err != nil {
		return nil, err
	}
	if invalid != nil {
		return generated.Postcrmv3objectstasksCreatedefaultAsteriskResponse{Body: invalid.body(), StatusCode: invalid.status, ContentType: "application/json"}, nil
	}
	return generated.Postcrmv3objectstasksCreate201JSONResponse{Body: object}, nil
}

func (s *server) Postcrmv3objectstaskssearchDoSearch(ctx context.Context, request generated.Postcrmv3objectstaskssearchDoSearchRequestObject) (generated.Postcrmv3objectstaskssearchDoSearchResponseObject, error) {
	page, err := s.search(ctx, "tasks", request.Body)
	if err != nil {
		return nil, err
	}
	return generated.Postcrmv3objectstaskssearchDoSearch200JSONResponse(page), nil
}

func (s *server) Getcrmv3objectstasksTaskIdGetById(ctx context.Context, request generated.Getcrmv3objectstasksTaskIdGetByIdRequestObject) (generated.Getcrmv3objectstasksTaskIdGetByIdResponseObject, error) {
	object, err := s.getObject(ctx, "tasks", request.TaskId)
	if errors.Is(err, sql.ErrNoRows) {
		return generated.Getcrmv3objectstasksTaskIdGetByIddefaultAsteriskResponse{Body: notFoundBody("task not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
	}
	if err != nil {
		return nil, err
	}
	out, err := s.withRequestedAssociations(ctx, "tasks", object, request.Params.Associations)
	if err != nil {
		return nil, err
	}
	return generated.Getcrmv3objectstasksTaskIdGetById200JSONResponse(out), nil
}

func (s *server) Patchcrmv3objectstasksTaskIdUpdate(ctx context.Context, request generated.Patchcrmv3objectstasksTaskIdUpdateRequestObject) (generated.Patchcrmv3objectstasksTaskIdUpdateResponseObject, error) {
	object, err := s.updateObject(ctx, "tasks", request.TaskId, propertiesFromUpdate(request.Body))
	if errors.Is(err, sql.ErrNoRows) {
		return generated.Patchcrmv3objectstasksTaskIdUpdatedefaultAsteriskResponse{Body: notFoundBody("task not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
	}
	if err != nil {
		return nil, err
	}
	return generated.Patchcrmv3objectstasksTaskIdUpdate200JSONResponse(object), nil
}

func (s *server) listPageWithAssociations(ctx context.Context, objectType string, archived *bool, properties, associations *[]string) (generated.CollectionResponseSimplePublicObjectWithAssociationsForwardPaging, error) {
	objects, err := s.listObjects(ctx, objectType, archivedBool(archived))
	if err != nil {
		return generated.CollectionResponseSimplePublicObjectWithAssociationsForwardPaging{}, err
	}
	results := make([]generated.SimplePublicObjectWithAssociations, 0, len(objects))
	for _, object := range objects {
		out, err := s.withRequestedAssociations(ctx, objectType, selectProperties(object, properties), associations)
		if err != nil {
			return generated.CollectionResponseSimplePublicObjectWithAssociationsForwardPaging{}, err
		}
		results = append(results, out)
	}
	return generated.CollectionResponseSimplePublicObjectWithAssociationsForwardPaging{Results: results}, nil
}

// ---- associations (v4) ----------------------------------------------------

func (s *server) Getcrmv4objectsObjectTypeObjectIdassociationsToObjectTypeGetPage(ctx context.Context, request generated.Getcrmv4objectsObjectTypeObjectIdassociationsToObjectTypeGetPageRequestObject) (generated.Getcrmv4objectsObjectTypeObjectIdassociationsToObjectTypeGetPageResponseObject, error) {
	fromType, okFrom := normalizeObjectType(request.ObjectType)
	toType, okTo := normalizeObjectType(request.ToObjectType)
	if !okFrom || !okTo {
		invalid := &apiError{http.StatusBadRequest, "VALIDATION_ERROR", "unknown object type"}
		return generated.Getcrmv4objectsObjectTypeObjectIdassociationsToObjectTypeGetPagedefaultAsteriskResponse{Body: invalid.body(), StatusCode: invalid.status, ContentType: "application/json"}, nil
	}
	exists, err := s.objectExists(ctx, fromType, request.ObjectId)
	if err != nil {
		return nil, err
	}
	if !exists {
		return generated.Getcrmv4objectsObjectTypeObjectIdassociationsToObjectTypeGetPagedefaultAsteriskResponse{Body: notFoundBody(singular[fromType] + " not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
	}
	ids, err := s.associatedIDs(ctx, fromType, request.ObjectId, toType)
	if err != nil {
		return nil, err
	}
	results := make([]generated.MultiAssociatedObjectWithLabel, 0, len(ids))
	for _, id := range ids {
		fromTypeID, toTypeID := objectTypeIDs[fromType], objectTypeIDs[toType]
		results = append(results, generated.MultiAssociatedObjectWithLabel{
			ToObjectId: id,
			AssociationTypes: []generated.AssociationSpecWithLabel{{
				Category: generated.AssociationSpecWithLabelCategoryHUBSPOTDEFINED, TypeId: defaultAssociationTypes[fromType+">"+toType],
				FromObjectTypeId: &fromTypeID, ToObjectTypeId: &toTypeID,
			}},
		})
	}
	return generated.Getcrmv4objectsObjectTypeObjectIdassociationsToObjectTypeGetPage200JSONResponse{Results: results}, nil
}

func (s *server) Putcrmv4objectsFromObjectTypeFromObjectIdassociationsdefaultToObjectTypeToObjectIdCreateDefault(ctx context.Context, request generated.Putcrmv4objectsFromObjectTypeFromObjectIdassociationsdefaultToObjectTypeToObjectIdCreateDefaultRequestObject) (generated.Putcrmv4objectsFromObjectTypeFromObjectIdassociationsdefaultToObjectTypeToObjectIdCreateDefaultResponseObject, error) {
	fail := func(e *apiError) (generated.Putcrmv4objectsFromObjectTypeFromObjectIdassociationsdefaultToObjectTypeToObjectIdCreateDefaultResponseObject, error) {
		return generated.Putcrmv4objectsFromObjectTypeFromObjectIdassociationsdefaultToObjectTypeToObjectIdCreateDefaultdefaultAsteriskResponse{Body: e.body(), StatusCode: e.status, ContentType: "application/json"}, nil
	}
	fromType, okFrom := normalizeObjectType(request.FromObjectType)
	toType, okTo := normalizeObjectType(request.ToObjectType)
	if !okFrom || !okTo {
		return fail(&apiError{http.StatusBadRequest, "VALIDATION_ERROR", "unknown object type"})
	}
	typeID, ok := defaultAssociationTypes[fromType+">"+toType]
	if !ok {
		return fail(&apiError{http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("%s cannot be associated with %s", fromType, toType)})
	}
	for _, end := range []struct{ kind, id string }{{fromType, request.FromObjectId}, {toType, request.ToObjectId}} {
		exists, err := s.objectExists(ctx, end.kind, end.id)
		if err != nil {
			return nil, err
		}
		if !exists {
			return fail(&apiError{http.StatusNotFound, "OBJECT_NOT_FOUND", fmt.Sprintf("%s %s does not exist", singular[end.kind], end.id)})
		}
	}
	if err := s.associate(ctx, fromType, request.FromObjectId, toType, request.ToObjectId); err != nil {
		return nil, err
	}
	now := s.clock.Now().UTC()
	reverseID := defaultAssociationTypes[toType+">"+fromType]
	result := func(from, to string, id int32) generated.PublicDefaultAssociation1 {
		return generated.PublicDefaultAssociation1{
			From: generated.PublicObjectId{Id: from}, To: generated.PublicObjectId{Id: to},
			AssociationSpec: generated.AssociationSpec{AssociationCategory: generated.AssociationSpecAssociationCategoryHUBSPOTDEFINED, AssociationTypeId: id},
		}
	}
	return generated.Putcrmv4objectsFromObjectTypeFromObjectIdassociationsdefaultToObjectTypeToObjectIdCreateDefault200JSONResponse{
		Status: generated.COMPLETE, StartedAt: now, CompletedAt: now,
		Results: []generated.PublicDefaultAssociation1{
			result(request.FromObjectId, request.ToObjectId, typeID),
			result(request.ToObjectId, request.FromObjectId, reverseID),
		},
	}, nil
}

// ---- owners ---------------------------------------------------------------

func (s *server) Getcrmv3ownerscrmv3owners(ctx context.Context, request generated.Getcrmv3ownerscrmv3ownersRequestObject) (generated.Getcrmv3ownerscrmv3ownersResponseObject, error) {
	owners, err := s.listOwners(ctx, archivedBool(request.Params.Archived))
	if err != nil {
		return nil, err
	}
	results := make([]generated.PublicOwner, 0, len(owners))
	for _, owner := range owners {
		if request.Params.Email != nil && !strings.EqualFold(*request.Params.Email, *owner.Email) {
			continue
		}
		results = append(results, owner)
	}
	return generated.Getcrmv3ownerscrmv3owners200JSONResponse{Results: results}, nil
}

func (s *server) Getcrmv3ownersOwnerIdGetById(ctx context.Context, request generated.Getcrmv3ownersOwnerIdGetByIdRequestObject) (generated.Getcrmv3ownersOwnerIdGetByIdResponseObject, error) {
	owners, err := s.listOwners(ctx, archivedBool(request.Params.Archived))
	if err != nil {
		return nil, err
	}
	want := strconv.Itoa(int(request.OwnerId))
	for _, owner := range owners {
		if owner.Id == want {
			return generated.Getcrmv3ownersOwnerIdGetById200JSONResponse(owner), nil
		}
	}
	return generated.Getcrmv3ownersOwnerIdGetByIddefaultAsteriskResponse{Body: notFoundBody("owner not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
}

func (s *server) listOwners(ctx context.Context, archived bool) ([]generated.PublicOwner, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, email, first_name, last_name, user_id, teams, archived, created_at, updated_at
		FROM owners WHERE archived=? ORDER BY rowid`, boolInt(archived))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var owners []generated.PublicOwner
	for rows.Next() {
		var id, email, first, last, teams, createdAt, updatedAt string
		var userID int32
		var archivedFlag int
		if err := rows.Scan(&id, &email, &first, &last, &userID, &teams, &archivedFlag, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		var fixtureTeams []fixtureTeam
		if err := json.Unmarshal([]byte(teams), &fixtureTeams); err != nil {
			return nil, err
		}
		publicTeams := make([]generated.PublicTeam, 0, len(fixtureTeams))
		for _, team := range fixtureTeams {
			publicTeams = append(publicTeams, generated.PublicTeam{Id: team.ID, Name: team.Name, Primary: team.Primary})
		}
		created, _ := time.Parse(time.RFC3339, createdAt)
		updated, _ := time.Parse(time.RFC3339, updatedAt)
		owners = append(owners, generated.PublicOwner{
			Id: id, Email: &email, FirstName: &first, LastName: &last, UserId: &userID, UserIdIncludingInactive: &userID,
			Teams: &publicTeams, Type: generated.PERSON, Archived: archivedFlag != 0, CreatedAt: created, UpdatedAt: updated,
		})
	}
	return owners, rows.Err()
}

// ---- pipelines ------------------------------------------------------------

func (s *server) Getcrmv3pipelinesObjectTypeGetAll(ctx context.Context, request generated.Getcrmv3pipelinesObjectTypeGetAllRequestObject) (generated.Getcrmv3pipelinesObjectTypeGetAllResponseObject, error) {
	objectType, ok := normalizeObjectType(request.ObjectType)
	if !ok {
		invalid := &apiError{http.StatusBadRequest, "VALIDATION_ERROR", "unknown object type " + request.ObjectType}
		return generated.Getcrmv3pipelinesObjectTypeGetAlldefaultAsteriskResponse{Body: invalid.body(), StatusCode: invalid.status, ContentType: "application/json"}, nil
	}
	pipelines, err := s.listPipelines(ctx, objectType, "")
	if err != nil {
		return nil, err
	}
	return generated.Getcrmv3pipelinesObjectTypeGetAll200JSONResponse{Results: pipelines}, nil
}

func (s *server) Getcrmv3pipelinesObjectTypePipelineIdGetById(ctx context.Context, request generated.Getcrmv3pipelinesObjectTypePipelineIdGetByIdRequestObject) (generated.Getcrmv3pipelinesObjectTypePipelineIdGetByIdResponseObject, error) {
	objectType, _ := normalizeObjectType(request.ObjectType)
	pipelines, err := s.listPipelines(ctx, objectType, request.PipelineId)
	if err != nil {
		return nil, err
	}
	if len(pipelines) == 0 {
		return generated.Getcrmv3pipelinesObjectTypePipelineIdGetByIddefaultAsteriskResponse{Body: notFoundBody("pipeline not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
	}
	return generated.Getcrmv3pipelinesObjectTypePipelineIdGetById200JSONResponse(pipelines[0]), nil
}

func (s *server) listPipelines(ctx context.Context, objectType, id string) ([]generated.Pipeline, error) {
	query := `SELECT id, label, display_order, stages, created_at FROM pipelines WHERE object_type=?`
	args := []any{objectType}
	if id != "" {
		query += ` AND id=?`
		args = append(args, id)
	}
	rows, err := s.db.QueryContext(ctx, query+` ORDER BY display_order, rowid`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	pipelines := []generated.Pipeline{}
	for rows.Next() {
		var pid, label, stagesRaw, createdAt string
		var order int32
		if err := rows.Scan(&pid, &label, &order, &stagesRaw, &createdAt); err != nil {
			return nil, err
		}
		var stages []fixtureStage
		if err := json.Unmarshal([]byte(stagesRaw), &stages); err != nil {
			return nil, err
		}
		created, _ := time.Parse(time.RFC3339, createdAt)
		publicStages := make([]generated.PipelineStage, 0, len(stages))
		for i, stage := range stages {
			metadata := stage.Metadata
			if metadata == nil {
				metadata = map[string]string{}
			}
			stageOrder := stage.DisplayOrder
			if stageOrder == 0 {
				stageOrder = int32(i)
			}
			publicStages = append(publicStages, generated.PipelineStage{
				Id: stage.ID, Label: stage.Label, DisplayOrder: stageOrder, Metadata: metadata, CreatedAt: created, UpdatedAt: created,
			})
		}
		pipelines = append(pipelines, generated.Pipeline{Id: pid, Label: label, DisplayOrder: order, Stages: publicStages, CreatedAt: created, UpdatedAt: created})
	}
	return pipelines, rows.Err()
}
