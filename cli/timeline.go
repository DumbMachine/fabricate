package cli

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/dumbmachine/fabricate/environment"
	"github.com/dumbmachine/fabricate/environments"
	"github.com/dumbmachine/fabricate/httpresource"
	"github.com/dumbmachine/fabricate/internal/output"
	"github.com/dumbmachine/fabricate/resources/all"
	"github.com/dumbmachine/fabricate/timeline"
	"github.com/spf13/cobra"
)

var (
	timelineDay int
	timelineRun string
)

var timelineCmd = &cobra.Command{
	Use:   "timeline",
	Short: "List and apply an environment's timeline of dated events",
	Long: `An environment can declare a timeline: a YAML file of dated events that
move its world forward (an email arrives, a customer replies, someone posts in
a channel). Day 0 is the seeded state; day N events happen on simulated day N.
Every event is an ordinary provider API call against one of the environment's
services, made as one of that service's identities.

Declare it in the manifest, relative to the manifest file:

  timeline: my-env.timeline.yaml

and write the file:

  apiVersion: fabricate.dev/v1alpha1
  kind: Timeline
  events:
    - id: d1-demo-request          # unique and stable
      day: 1                       # integer >= 1
      at: "09:20"                  # orders events within the day
      service: gmail               # a service in the environment
      as: owner                    # owner (default) or an identity, e.g. daniel
      request: {method: POST, path: /gmail/v1/users/me/messages, body: {raw: !base64url "..."}}
      note: One line saying what this means in the story.

A request body may use the !base64url tag on a string to have fab encode it
(Gmail's raw RFC 2822 message). 'as' is the service's own token ("owner"), a
bare identity name the resource understands (daniel becomes xoxp-fab-daniel
for Slack), or a full sandbox identity token.

Applying finds the live run of the environment by name (fab run writes a
run.json into the run's log directory while it is up), sends the day's events
in 'at' order, and records each applied event id in that run's directory so a
day applied twice sends nothing twice. The first failing event stops the day.`,
}

var timelineListCmd = &cobra.Command{
	Use:     "list <environment-or-manifest>",
	Aliases: []string{"ls"},
	Short:   "List the events of an environment's timeline",
	Args:    cobra.ExactArgs(1),
	RunE: func(_ *cobra.Command, args []string) error {
		_, tl, err := resolveTimeline(args[0])
		if err != nil {
			return err
		}
		format, err := entityFormat()
		if err != nil {
			return err
		}
		return writeTimelineList(os.Stdout, tl.Sorted(), format)
	},
}

var timelineApplyCmd = &cobra.Command{
	Use:   "apply <environment-or-manifest> --day N",
	Short: "Apply one day's events to the running environment",
	Long: `Apply sends day N's events, in 'at' order, to the live run of the environment
(the newest, or --run <run id>). Applying a day again skips events already
applied in that run and reports their original created ids. Output lists each
event id, its status (applied, already_applied, failed, not_run), and the ids
the provider answered with (message id, thread id, ts, object id).`,
	Args: cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if timelineDay < 1 {
			return fmt.Errorf("timeline apply: --day must be an integer >= 1")
		}
		spec, tl, err := resolveTimeline(args[0])
		if err != nil {
			return err
		}
		format, err := entityFormat()
		if err != nil {
			return err
		}
		run, err := environment.FindRun(spec.Metadata.Name, timelineRun)
		if err != nil {
			return err
		}
		ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		applier := &timeline.Applier{Run: run, Prefixes: identityPrefixes(spec, all.Registry())}
		results, applyErr := applier.Apply(ctx, tl, timelineDay)
		if results != nil {
			if err := writeTimelineApply(os.Stdout, run, timelineDay, results, format); err != nil {
				return err
			}
		}
		return applyErr
	},
}

func init() {
	timelineApplyCmd.Flags().IntVar(&timelineDay, "day", 0, "Simulated day to apply (day 0 is the seeded state)")
	timelineApplyCmd.Flags().StringVar(&timelineRun, "run", "", "Run id to apply to (default: the newest live run)")
	timelineCmd.AddCommand(timelineListCmd, timelineApplyCmd)
	rootCmd.AddCommand(timelineCmd)
}

func resolveTimeline(target string) (environment.Spec, *timeline.Timeline, error) {
	spec, err := environments.Resolve(target)
	if err != nil {
		return spec, nil, err
	}
	tl, err := environments.LoadTimeline(spec)
	if err != nil {
		return spec, nil, err
	}
	if tl == nil {
		return spec, nil, fmt.Errorf("environment %q declares no timeline (add timeline: <file> to its manifest)", spec.Metadata.Name)
	}
	if err := tl.Validate(timelineServices(spec, all.Registry())); err != nil {
		return spec, nil, err
	}
	return spec, tl, nil
}

func timelineServices(spec environment.Spec, registry *httpresource.Registry) map[string]timeline.ServiceInfo {
	services := map[string]timeline.ServiceInfo{}
	for name, prefixes := range identityPrefixes(spec, registry) {
		services[name] = timeline.ServiceInfo{IdentityPrefixes: prefixes}
	}
	return services
}

func identityPrefixes(spec environment.Spec, registry *httpresource.Registry) map[string][]string {
	out := map[string][]string{}
	for name, service := range spec.Services {
		out[name] = nil
		if resource, ok := registry.Get(service.Resource); ok {
			out[name] = resource.Descriptor().IdentityTokenPrefixes
		}
	}
	return out
}

// validateEnvironmentTimeline checks a declared timeline during
// fab environment validate. An environment without one is fine.
func validateEnvironmentTimeline(spec environment.Spec, registry *httpresource.Registry) error {
	tl, err := environments.LoadTimeline(spec)
	if err != nil || tl == nil {
		return err
	}
	return tl.Validate(timelineServices(spec, registry))
}

func writeTimelineList(w io.Writer, events []timeline.Event, format output.Format) error {
	if format == output.FormatJSON {
		type row struct {
			Day     int    `json:"day"`
			At      string `json:"at"`
			ID      string `json:"id"`
			Service string `json:"service"`
			As      string `json:"as,omitempty"`
			Note    string `json:"note"`
		}
		rows := make([]row, 0, len(events))
		for _, e := range events {
			rows = append(rows, row{e.Day, e.At, e.ID, e.Service, e.As, e.Note})
		}
		return output.JSON(w, rows)
	}
	rows := make([][]string, 0, len(events))
	for _, e := range events {
		rows = append(rows, []string{fmt.Sprint(e.Day), e.At, e.ID, e.Service, e.Note})
	}
	writeEntityTable(w, []string{"DAY", "AT", "ID", "SERVICE", "NOTE"}, rows)
	return nil
}

func writeTimelineApply(w io.Writer, run environment.RunRecord, day int, results []timeline.Result, format output.Format) error {
	if format == output.FormatJSON {
		return output.JSON(w, map[string]any{"environment": run.Environment, "runId": run.RunID, "day": day, "events": results})
	}
	rows := make([][]string, 0, len(results))
	for _, r := range results {
		created := make([]string, 0, len(r.Created))
		for key, value := range r.Created {
			created = append(created, fmt.Sprintf("%s=%v", key, value))
		}
		detail := strings.Join(created, " ")
		if r.Error != "" {
			detail = r.Error
		}
		rows = append(rows, []string{r.At, r.ID, r.Service, r.Status, detail})
	}
	writeEntityTable(w, []string{"AT", "ID", "SERVICE", "STATUS", "CREATED"}, rows)
	return nil
}
