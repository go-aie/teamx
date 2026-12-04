package gitlab

import (
	"encoding/json"
	"flag"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"strconv"
)

func configureGroupMemberFlags(f *flag.FlagSet) func() json.RawMessage {
	var in memberPatchWire
	f.Func("todos-enabled", "GitLab personal todos: true or false; preserves other sources", func(s string) error {
		if s != "true" && s != "false" {
			return notification.ErrRequest
		}
		v, err := strconv.ParseBool(s)
		in.TodosEnabled = &v
		return err
	})
	f.Func("events-enabled", "GitLab project activity: true or false", func(s string) error {
		if s != "true" && s != "false" {
			return notification.ErrRequest
		}
		v, _ := strconv.ParseBool(s)
		in.EventsEnabled = &v
		return nil
	})
	f.Int64Var(&in.ProjectID, "project-id", 0, "exact native project ID")
	f.StringVar(&in.ProjectPath, "project-path", "", "exact path_with_namespace")
	f.Func("event-type", "activity type; repeat; empty clears filter", func(s string) error {
		if in.EventsFilter == nil {
			in.EventsFilter = &settings.EventsFilter{Types: []string{}}
		}
		if s != "" {
			in.EventsFilter.Types = append(in.EventsFilter.Types, s)
		}
		return nil
	})
	f.Func("todo-reason", "todo reason; repeat; empty selects none", func(s string) error {
		if in.TodosFilter == nil {
			in.TodosFilter = &settings.TodosFilter{}
		}
		if in.TodosFilter.Reasons == nil {
			in.TodosFilter.Reasons = []string{}
		}
		if s != "" {
			in.TodosFilter.Reasons = append(in.TodosFilter.Reasons, s)
		}
		return nil
	})
	f.Func("todo-type", "todo type; repeat; empty selects none", func(s string) error {
		if in.TodosFilter == nil {
			in.TodosFilter = &settings.TodosFilter{}
		}
		if in.TodosFilter.Types == nil {
			in.TodosFilter.Types = []string{}
		}
		if s != "" {
			in.TodosFilter.Types = append(in.TodosFilter.Types, s)
		}
		return nil
	})

	return func() json.RawMessage { b, _ := json.Marshal(in); return b }
}
