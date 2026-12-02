package hubspot

// Owners and pipelines, from HubSpot's CRM Owners v3 and Pipelines v3 release
// specs (UPSTREAM.md). Notes, tasks and associations are served by ext.go.

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/dumbmachine/fabricate/resources/hubspot/generated"
)

func notFoundJSON(message string) *strings.Reader {
	payload, _ := json.Marshal(map[string]any{"status": "error", "message": message, "category": "OBJECT_NOT_FOUND"})
	return strings.NewReader(string(payload))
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
	return generated.Getcrmv3ownersOwnerIdGetByIddefaultAsteriskResponse{Body: notFoundJSON("owner not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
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
	objectType, ok := canonicalType(request.ObjectType)
	if !ok {
		payload, _ := json.Marshal(map[string]any{"status": "error", "message": "unknown object type " + request.ObjectType, "category": "VALIDATION_ERROR"})
		return generated.Getcrmv3pipelinesObjectTypeGetAlldefaultAsteriskResponse{Body: strings.NewReader(string(payload)), StatusCode: http.StatusBadRequest, ContentType: "application/json"}, nil
	}
	pipelines, err := s.listPipelines(ctx, objectType, "")
	if err != nil {
		return nil, err
	}
	return generated.Getcrmv3pipelinesObjectTypeGetAll200JSONResponse{Results: pipelines}, nil
}

func (s *server) Getcrmv3pipelinesObjectTypePipelineIdGetById(ctx context.Context, request generated.Getcrmv3pipelinesObjectTypePipelineIdGetByIdRequestObject) (generated.Getcrmv3pipelinesObjectTypePipelineIdGetByIdResponseObject, error) {
	objectType, _ := canonicalType(request.ObjectType)
	pipelines, err := s.listPipelines(ctx, objectType, request.PipelineId)
	if err != nil {
		return nil, err
	}
	if len(pipelines) == 0 {
		return generated.Getcrmv3pipelinesObjectTypePipelineIdGetByIddefaultAsteriskResponse{Body: notFoundJSON("pipeline not found"), StatusCode: http.StatusNotFound, ContentType: "application/json"}, nil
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
