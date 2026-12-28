//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/lark/settings"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// One explicit destination per run. Never fall back to the historical DSH
// sample, an ambient login, or another backend when this file is absent.
type memberLarkInput struct {
	larkRealInput
	App      string   `json:"app_id"`
	Tenant   string   `json:"tenant_key"`
	User     string   `json:"open_id"`
	Names    []string `json:"names"`
	Messages []string `json:"message_ids"`
	Texts    []string `json:"texts"`
	Backend  string   `json:"backend"`
	Model    string   `json:"model"`
	Allow    bool     `json:"allow_local_worker_model_and_room"`
}

func (q memberLarkInput) valid(backend string) bool {
	// Notification acceptance uses one distinct message per group.
	return len(q.Messages) == len(q.Chats) && q.validSample(backend, 300) &&
		(len(q.Chats) == 1 || q.Texts[0] != q.Texts[1])
}

func (q memberLarkInput) validSample(backend string, maxSeconds int64) bool {
	if !q.Allow || q.Backend != backend || q.Model == "" || q.Profile == "" || q.Brand != "feishu" ||
		!strings.HasPrefix(q.App, "cli_") || q.Tenant == "" || !settings.NativeID(q.User, "ou_") ||
		q.Start <= 0 || q.End-q.Start <= 10 || q.End-q.Start > maxSeconds || q.End >= time.Now().Unix() {
		return false
	}
	if len(q.Chats) < 1 || len(q.Chats) > 2 || len(q.Chats) != len(q.Names) ||
		len(q.Messages) == 0 || len(q.Messages) != len(q.Texts) {
		return false
	}
	if len(q.Chats) == 2 && (q.Chats[0] == q.Chats[1] || q.Names[0] == q.Names[1]) {
		return false
	}
	for i, id := range q.Chats {
		if !settings.NativeID(id, "oc_") ||
			!validText(q.Names[i]) || strings.ContainsAny(q.Names[i], "「」\r\n") {
			return false
		}
	}
	for i, id := range q.Messages {
		if !settings.NativeID(id, "om_") || slices.Contains(q.Messages[:i], id) ||
			!validText(q.Texts[i]) || len(q.Texts[i]) > 512 || strings.ContainsAny(q.Texts[i], "\r\n\"\\<>&") || strings.Contains(strings.Join(q.Names, ""), q.Texts[i]) {
			return false
		}
	}
	return true
}

func TestRemoteMemberLarkReal(t *testing.T) {
	mode := os.Getenv("TEAMX_REMOTE_MEMBER_REAL")
	backend, ok := strings.CutPrefix(mode, "lark-notifications-")
	if !ok {
		t.Skip("explicit Lark notification backend and private sample required")
	}
	backend, fixture := strings.CutPrefix(backend, "fixture-")
	if backend != "claude" && backend != "codex" {
		t.Fatal("choose one Lark notification backend")
	}
	var q memberLarkInput
	if fixture {
		q = memberLarkFixture()
		if os.Getenv("TEAMX_LARK_NOTIFICATIONS_SINGLE") == "1" {
			q.Chats, q.Names, q.Messages, q.Texts = q.Chats[:1], q.Names[:1], q.Messages[:1], q.Texts[:1]
		}
		t.Log("local Lark CLI fixture, real model")
	} else {
		path := os.Getenv("TEAMX_LARK_NOTIFICATIONS_INPUT")
		if !filepath.IsAbs(path) {
			t.Fatal("absolute private TEAMX_LARK_NOTIFICATIONS_INPUT required")
		}
		raw, err := os.ReadFile(path)
		if err != nil || json.Unmarshal(raw, &q) != nil || !q.valid(backend) {
			t.Fatal("invalid Lark notification source, sample, or destination")
		}
		t.Log("real Feishu search, real model")
	}
	cases := []string{"mixed", "notice", "room", "target", "disable"}
	for _, name := range cases {
		if !t.Run(name, func(t *testing.T) {
			s := q.sample(fixture, name == "mixed")
			switch name {
			case "mixed":
			case "notice":
				s.question = ""
			default:
				s.fault = name
			}
			runRemoteSample(t, "d4a-"+backend, &s)
		}) {
			break
		}
	}
}

func memberLarkFixture() memberLarkInput {
	return memberLarkInput{
		larkRealInput: larkRealInput{Profile: "fixture", Brand: "feishu", Chats: []string{"oc_release", "oc_duty"}, Start: 99, End: 111},
		App:           "cli_fixture", Tenant: "account_tenant", User: "ou_reader",
		Names:    []string{"发布验证群", "值班验证群"},
		Messages: []string{"om_0", "om_1"},
		Texts:    []string{"本次代号是 " + rand.Text()[:8], "本次代号是 " + rand.Text()[:8]},
	}
}

func (q memberLarkInput) sample(fixture, paginate bool) selectionSample {
	s := selectionSample{labels: q.Names}
	if code, ok := strings.CutPrefix(q.Texts[0], "本次代号是 "); ok && settings.Component(code) {
		s.code = code
		s.question = strings.Replace(privateQuestion, "发布验证群", q.Names[0], 1)
	} else {
		s.code = q.Texts[0]
		s.question = "只看飞书「" + q.Names[0] + "」，将本次收到的唯一一条消息的正文原样回复到这里。只回复正文。"
	}
	if len(q.Chats) == 2 {
		s.other = q.Texts[1]
		if code, ok := strings.CutPrefix(s.other, "本次代号是 "); ok && settings.Component(code) {
			s.other = code
		}
	}
	s.collect = func(t *testing.T, d remoteDM, members []MemberState) lark.State {
		var h *larkHarness
		if fixture {
			h = s.fixture(t, d, members)
		} else {
			report := d.proxy.Status().ForRuntime(members[0].Runner.Runtime).Report
			if report == nil || report.Agent != q.Backend || report.Model != q.Model {
				t.Fatal("unapproved worker destination")
			}
			c := realLarkPlatform(t, d.m, q.larkRealInput)
			h = &larkHarness{t: t, m: d.m, svc: d.svc, room: roomSummary{RoomIdentity: d.id.RoomIdentity, IsDirect: true}, members: members, c: c}
		}
		return q.collect(t, d, h, paginate)
	}
	return s
}

// Preserve the production reader and authentication. A single hit per
// search page exercises native cursors with only two authorized messages.
type memberSearchReader struct {
	*lark.Client
	input    memberLarkInput
	t        *testing.T
	paginate bool
}

func (r memberSearchReader) SearchMessages(ctx context.Context, a platform.AccountIdentity, req lark.MessageSearchRequest) (lark.MessageSearchPage, error) {
	q := r.input
	if !q.account(a) || req.ChatType != "group" || len(req.ChatIDs) != len(q.Chats) || !slices.Contains(req.ChatIDs, q.Chats[0]) || len(q.Chats) == 2 && !slices.Contains(req.ChatIDs, q.Chats[1]) ||
		req.FromID != "" || req.IsAtMe || req.Start.Unix() < q.Start || req.End.Unix() > q.End {
		return lark.MessageSearchPage{}, errors.New("outside approved search")
	}
	// Exercise native cursors in the mixed scenario. Rechecks and
	// recovery scenarios use the production page size.
	if r.paginate && req.End.Unix() < q.End {
		req.PageSize = 1
	}
	page, err := r.Client.SearchMessages(ctx, a, req)
	if err != nil {
		var native *lark.Error
		if errors.As(err, &native) {
			r.t.Logf("search continuation=%t error=%s native=%d", req.PageToken != "", native.Code, native.NativeCode)
		}
		return lark.MessageSearchPage{}, err
	}
	// Reject unexpected hits before the runner can fetch message bodies.
	for _, hit := range page.Items {
		i := slices.Index(q.Chats, hit.MetaData.ChatID)
		if i < 0 || hit.ID != q.Messages[i] {
			return lark.MessageSearchPage{}, errors.New("unapproved message in search window")
		}
	}
	return page, nil
}

func (q memberLarkInput) account(a platform.AccountIdentity) bool {
	return a.Provider == "lark" && a.Instance == lark.Origin(q.Brand) && a.Tenant.Value == q.Tenant &&
		a.ID.Namespace == "lark:open_id:"+q.App && a.ID.Value == q.User
}

func (q memberLarkInput) collect(t *testing.T, d remoteDM, h *larkHarness, paginate bool) lark.State {
	if !q.account(h.c.Validation.Account) {
		t.Fatal("unexpected verified account")
	}
	src := d.m.notifications.Source(lark.MessagesSourceID).(*lark.SearchSource)
	reader := src.Reader
	src.Reader = func(scope lark.QueryScope) (lark.MessageReader, error) {
		base, err := reader(scope)
		if err != nil {
			return nil, err
		}
		client, ok := base.(*lark.Client)
		if !ok || scope.Profile.Profile != q.Profile || !q.account(scope.Binding.Account) {
			return nil, ErrIdentity
		}
		return memberSearchReader{Client: client, input: q, t: t, paginate: paginate}, nil
	}
	// Freeze two overlapping production windows. The clock never allows
	// collection beyond the approved end, including during retries.
	h.clock = &eventTestClock{now: time.Unix(q.End-9, 0).UTC()}
	h.m.notifications.Clock = h.clock.get
	cfg := privateSubscription(t, d, h, q.Chats)
	cfg.BackfillStart = time.Unix(q.Start, 0).UTC()
	initial := searchConfigHTTP(t, h, nil, cfg)
	if initial.Search == nil || len(initial.Search.Branches) != 1 || initial.Search.Branches[0].Kind != "groups" ||
		initial.Baseline.Unix() != q.Start || initial.Config.Private.Enabled || initial.Config.Target != inboxTarget(d.id) ||
		!q.account(initial.Binding.Account) {
		t.Fatal("unexpected subscription baseline")
	}
	var state lark.State
	for _, end := range []int64{q.End - 10, q.End} {
		if end == q.End {
			h.clock.add(10 * time.Second)
		}
		state = finishLarkSearch(t, h, end)
		m := state.Search.Metrics
		t.Logf("search through=%ds pages=%d hits=%d batches=%d singles=%d accepted=%d pending=%d", end-q.Start, m.Pages, m.Hits, m.Batches, m.Singles, m.Accepted, len(state.Inbox))
		if state.SubscriptionID != initial.SubscriptionID || state.SubscriptionVersion != initial.SubscriptionVersion || state.Binding != initial.Binding ||
			!q.approved(state, end) {
			t.Fatal("unapproved source record or mismatched route")
		}
	}
	n := len(q.Chats)
	m := state.Search.Metrics
	if len(state.Inbox) != n || int(m.Accepted) != n || int(m.Hits) <= n || m.Pages < 2 || paginate && int(m.Pages) <= n {
		t.Fatal("missing indexed sample or overlap evidence")
	}
	return state
}

func (q memberLarkInput) approved(s lark.State, end int64) bool {
	if len(s.Inbox) != len(s.Observed) || len(s.Inbox) > len(q.Chats) {
		return false
	}
	seen := map[string]bool{}
	for key, e := range s.Inbox {
		m, item := e.Message, e.Item
		i := slices.Index(q.Chats, m.ChatID)
		chat := s.Chats[m.ChatID]
		var body struct {
			Text string `json:"text"`
		}
		if i < 0 || seen[m.ChatID] || m.ID != q.Messages[i] || chat.Chat.Name != q.Names[i] || chat.Chat.Mode != "group" ||
			!chat.Chat.Relation.ValidFor(s.Binding.Account, m.ChatID) || chat.Completed != end ||
			m.Type != "text" || m.Deleted || m.IsUpdated || len(m.Mentions) != 0 || json.Unmarshal([]byte(m.Body.Content), &body) != nil ||
			body.Text != q.Texts[i] || !strings.Contains(item.Text, body.Text) ||
			!s.Observed[key].Accepted || item.Route.Target != s.Config.Target || item.Route.Version != s.SubscriptionVersion ||
			item.Source.Reference.ChatID.Value != m.ChatID || item.Source.Reference.Target.ID.Value != m.ID {
			return false
		}
		seen[m.ChatID] = true
	}
	return true
}

func TestRemoteMemberLarkScope(t *testing.T) {
	q := memberLarkFixture()
	q.Backend, q.Model = "codex", "test"
	if q.valid("codex") {
		t.Fatal("accepted missing destination authorization")
	}
	q.Allow = true
	if !q.valid("codex") || q.valid("claude") || q.validRead("codex") {
		t.Fatal("wrong destination authorization")
	}
	discussion := q
	discussion.Chats, discussion.Names = q.Chats[:1], q.Names[:1]
	if !discussion.validRead("codex") || discussion.validRead("claude") || discussion.valid("codex") {
		t.Fatal("single-group discussion must only authorize the selected reader")
	}
	discussion.Messages = []string{q.Messages[0], q.Messages[0]}
	if discussion.validRead("codex") {
		t.Fatal("duplicate message IDs cannot prove distinct source messages")
	}
	s := q.sample(true, true)
	d := newRemoteDM(t, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, s.execute(t)))
	})
	collect := s.collect
	s.collect = func(t *testing.T, d remoteDM, members []MemberState) lark.State {
		state := collect(t, d, members)
		wrong := q
		wrong.Texts = []string{"different text", q.Texts[1]}
		if wrong.approved(state, q.End) {
			t.Fatal("accepted changed sample")
		}
		wrong = q
		wrong.Messages = []string{q.Messages[1], q.Messages[0]}
		if wrong.approved(state, q.End) {
			t.Fatal("accepted wrong native identity")
		}
		meta := state.Metadata()
		for _, scope := range []string{"private", "all", "mentions"} {
			cfg := state.Config
			switch scope {
			case "private":
				cfg.Private.Enabled = true
			case "all":
				cfg.Groups.Scope = "all"
			case "mentions":
				cfg.Groups.MessageMode, cfg.Groups.AtMe = "mentions", true
			}
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.m.configureSelectedNotification(t.Context(), meta.Key, meta.Version, raw); !errors.Is(err, ErrIdentity) {
				t.Fatal("unexpected remote scope", scope, err)
			}
		}
		changed := state.PendingItems()[0]
		changed.Text = "different text"
		if err := d.m.commitPlatformNotification(t.Context(), meta, changed); !errors.Is(err, notification.ErrIdentity) {
			t.Fatal("delivery accepted a substituted body", err)
		}
		meta.PlatformID = "another-platform"
		if err := d.m.commitPlatformNotification(t.Context(), meta, state.PendingItems()[0]); !errors.Is(err, notification.ErrIdentity) {
			t.Fatal("delivery did not recheck the platform connection", err)
		}
		return state
	}
	start, posted := s.start(t, d)
	d.check(t, start, posted, s.code, 14*time.Second)
	s.verify(t, d, 1)
}

func (s selectionSample) auditLark(t *testing.T, d remoteDM, dir string, claude bool, trace []link.Event, counts map[string]int, jobs []link.Job) {
	if len(jobs) == 0 || jobs[0].Inbox == nil {
		t.Fatal("missing initial directory")
	}
	var catalog inputstream.Directory
	if json.Unmarshal([]byte(*jobs[0].Inbox), &catalog) != nil {
		t.Fatal("invalid directory")
	}
	labels := map[string]bool{}
	for _, entry := range catalog.Streams {
		if entry.Kind == "notification" && entry.Pending == 1 {
			labels[entry.Label] = true
		}
	}
	if len(labels) != len(s.labels) {
		t.Fatal("wrong group count")
	}
	for _, name := range s.labels {
		if !labels[name] {
			t.Fatal("wrong group directory")
		}
	}
	for _, job := range jobs {
		raw, _ := json.Marshal(job)
		if strings.Contains(string(raw), s.code) || s.other != "" && strings.Contains(string(raw), s.other) {
			t.Fatal("body leaked into job")
		}
	}
	last := jobs[len(jobs)-1]
	if !d.proxy.Status().CompletedMember(last.ID, last.Member, last.Binding.Generation, link.Digest(last)) {
		t.Fatal("missing final device exit")
	}
	var proofs []string
	for _, e := range trace {
		if e.Kind == "proof" {
			proofs = append(proofs, e.Body)
		}
	}
	if s.fault == "disable" {
		if len(jobs) != 1 || counts["inbox_read"] != 1 || counts["finish"] != 1 || counts["inbox_done"]+counts["authorize"]+counts["send"] != 0 || len(proofs) != 1 || !strings.Contains(proofs[0], s.question) {
			t.Fatal("work after revocation", counts)
		}
	}
	if s.question == "" || s.fault == "disable" {
		s.auditNative(t, dir, claude, proofs, counts["inbox_read"])
	}
	t.Log("selection", counts)
}
