package gitlab

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gitlab/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"time"
)

func channelConfiguration(id notification.SourceID) *platforms.ChannelConfiguration {
	return &platforms.ChannelConfiguration{
		Defaults: func(t notification.Target) any {
			if id == gitlab.EventsSourceID {
				return gitlab.EventsConfig{Target: t, IntervalSeconds: settings.DefaultIntervalSeconds}
			}
			return gitlab.TodosConfig{Target: t, IntervalSeconds: settings.DefaultIntervalSeconds}
		}, ReconfigureOnSync: id == gitlab.TodosSourceID, RequireInitialAccount: id == gitlab.TodosSourceID,
		Normalize: func(config any, current notification.State) (any, platforms.NotificationConfigHeader, error) {
			if id == gitlab.EventsSourceID {
				c, ok := config.(gitlab.EventsConfig)
				if !ok {
					return nil, platforms.NotificationConfigHeader{}, notification.ErrRequest
				}
				var prior *gitlab.EventsState
				if current != nil {
					v, ok := platforms.NotificationNative(current).(gitlab.EventsState)
					if !ok {
						return nil, platforms.NotificationConfigHeader{}, notification.ErrInvalid
					}
					prior = &v
				}
				var err error
				c.Target, err = c.Target.Normalize()
				if err != nil {
					return nil, platforms.NotificationConfigHeader{}, err
				}
				if prior != nil {
					if c.PlatformID == "" {
						c.PlatformID = prior.Config.PlatformID
					}
					if c.Project == "" {
						c.Project = prior.Config.Project
					}
					if !c.Enabled {
						c.PlatformID, c.Project = prior.Config.PlatformID, prior.Config.Project
					}
				}
				// Project URL interpretation needs the admitted account origin in Prepare.
				return c, platforms.NotificationConfigHeader{PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled}, nil
			}
			c, ok := config.(gitlab.TodosConfig)
			if !ok {
				return nil, platforms.NotificationConfigHeader{}, notification.ErrRequest
			}
			if current != nil {
				s, ok := platforms.NotificationNative(current).(gitlab.TodosState)
				if !ok {
					return nil, platforms.NotificationConfigHeader{}, notification.ErrInvalid
				}
				if c.PlatformID == "" {
					c.PlatformID = s.Binding.PlatformID
				}
			}
			var err error
			c.Target, err = c.Target.Normalize()
			if err == nil {
				c, err = gitlab.NormalizeTodosConfig(c)
			}
			return c, platforms.NotificationConfigHeader{PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled}, err
		},
		Prepare: func(config any, current notification.State, a registry.Account) (platforms.ChannelPlan, error) {
			p := platforms.ChannelPlan{Config: config}
			if id == gitlab.EventsSourceID {
				c := config.(gitlab.EventsConfig)
				var b platform.ProjectBinding
				var old *gitlab.EventsState
				if current != nil {
					s := platforms.NotificationNative(current).(gitlab.EventsState)
					old = &s
					b = s.Binding
				}
				if c.Enabled {
					if c.PlatformID != "" {
						var e error
						c.Project, e = settings.ProjectPath(a.URL, c.Project)
						if e != nil {
							return p, e
						}
						b = platform.ProjectBinding{Provider: "gitlab", URL: a.URL, Project: c.Project, PlatformID: a.PlatformID, PlatformGeneration: a.Generation}
						if old != nil && old.Binding == (platform.ProjectBinding{Provider: "gitlab", URL: b.URL, Project: b.Project, PlatformID: b.PlatformID, PlatformGeneration: b.PlatformGeneration, ProjectID: old.Binding.ProjectID}) && old.UserID == a.UserID {
							b.ProjectID = old.Binding.ProjectID
						} else {
							p.VerifyProject = true
						}
					} else if old == nil || old.Config.PlatformID != "" {
						return p, notification.ErrRequest
					}
				}
				var e error
				c, e = gitlab.NormalizeEventsConfig(c)
				if e != nil {
					return p, e
				}
				p.Config, p.Evidence, p.Project = c, b, &b
				p.Replacement = old != nil && c.Enabled && (b != old.Binding || a.UserID != old.UserID)
				return p, nil
			}
			c := config.(gitlab.TodosConfig)
			var b gitlab.TodosBinding
			if current == nil || c.Enabled {
				b = todosBinding(a)
			} else {
				b = platforms.NotificationNative(current).(gitlab.TodosState).Binding
			}
			p.Evidence = b
			if current != nil {
				old := platforms.NotificationNative(current).(gitlab.TodosState)
				p.Replacement = c.Enabled && !old.Binding.SameAccount(b)
			}
			return p, nil
		},
		Verified: func(p platforms.ChannelPlan, projectID int64) (platforms.ChannelPlan, error) {
			if id != gitlab.EventsSourceID || p.Project == nil || projectID <= 0 {
				return p, notification.ErrRequest
			}
			b := *p.Project
			b.ProjectID = projectID
			p.Project = &b
			p.Evidence = b
			return p, nil
		},
		WithBackfill: func(config any, seconds int, start time.Time) any {
			switch c := config.(type) {
			case gitlab.EventsConfig:
				c.BackfillSeconds, c.BackfillStart = seconds, start
				return c
			case gitlab.TodosConfig:
				c.BackfillSeconds, c.BackfillStart = seconds, start
				return c
			}
			return nil
		},
		BindingMatches: func(state notification.State, a registry.Account) bool { return channelAccountApplied(state, a) },
		ScopeFailed: func(state notification.State, err error) notification.State {
			if s, ok := platforms.NotificationNative(state).(gitlab.TodosState); ok {
				return s.ScopeFailed(err)
			}
			return state
		},
	}
}
