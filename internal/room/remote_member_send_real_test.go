//go:build e2e && (darwin || linux)

package room

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

type larkGroupInput struct {
	Profile        string `json:"profile"`
	GroupID        string `json:"group_id"`
	GroupName      string `json:"group_name"`
	ExpectedUserID string `json:"expected_user_id"`
	Body           string `json:"body"`
	DispatchRecord string `json:"dispatch_record"`
}

// This transparent executable forwards to the real CLI, with the actual pinned
// config and keychain. It rejects all writes except one exact authorized POST.
// The exclusive dispatch file is outside the fresh Room directory, so another
// test run/session cannot replay a possibly dispatched request.
const larkGroupRealCLI = `#!/usr/bin/env -S python3 -S
import json,sys,os,subprocess,datetime
cfg=json.loads(%s)
a=sys.argv[1:]
assert a[:2]==['--profile',cfg['profile']]
b=a[2:];is_post=False
if b[:3]==['api','POST','/open-apis/im/v1/messages']:
 assert b[-4:]==['--as','user','--format','json']
 params=json.loads(b[b.index('--params')+1]);payload=json.loads(b[b.index('--data')+1])
 assert params=={'receive_id_type':'chat_id'}
 assert payload=={'receive_id':cfg['group_id'],'msg_type':'text','content':json.dumps({'text':cfg['body']},ensure_ascii=False,separators=(',',':')),'uuid':cfg['key']} or (payload['receive_id']==cfg['group_id'] and payload['msg_type']=='text' and json.loads(payload['content'])=={'text':cfg['body']} and payload['uuid']==cfg['key'] and set(payload)=={'receive_id','msg_type','content','uuid'})
 assert os.environ.get('LARKSUITE_CLI_CONFIG_DIR'), 'fixed account config required'
 fd=os.open(cfg['dispatch_record'],os.O_WRONLY|os.O_CREAT|os.O_EXCL,0o600)
 with os.fdopen(fd,'w') as f:
  json.dump({'status':'unknown','attempts':1,'group_id':cfg['group_id'],'body':cfg['body'],'uuid':cfg['key'],'time':datetime.datetime.now(datetime.timezone.utc).isoformat()},f,ensure_ascii=False);f.flush();os.fsync(f.fileno())
 is_post=True
elif 'chats' in cfg and b[:3]==['api','POST','/open-apis/im/v1/messages/search']:
 assert b[3]=='--params' and b[5]=='--data' and b[7:]==['--as','user','--format','json']
 data=json.loads(b[6]);f=data['filter'];times=f['time_range']
 assert data['query']=='' and f['chat_type']=='group' and sorted(f['chat_ids'])==sorted(cfg['chats'])
 def stamp(k):return datetime.datetime.fromisoformat(times[k].replace('Z','+00:00')).timestamp()
 assert cfg['start']<=stamp('start_time')<stamp('end_time')<=cfg['end']
elif b[:2]==['api','GET']:
 path=b[2]
 allowed=['/open-apis/authen/v1/user_info','/open-apis/im/v1/chats/'+cfg['group_id'],'/open-apis/im/v1/chats/'+cfg['group_id']+'/members']
 if 'chats' in cfg:
  for cid in cfg['chats']:
   allowed.extend(['/open-apis/im/v1/chats/'+cid,'/open-apis/im/v1/chats/'+cid+'/members'])
  allowed.extend('/open-apis/im/v1/messages/'+mid for mid in cfg['messages'])
  if path=='/open-apis/im/v1/messages/mget':
   assert b[3]=='--params' and set(json.loads(b[4])['message_ids'])<=set(cfg['messages'])
   allowed.append(path)
 if path=='/open-apis/im/v1/messages' and cfg['history'] and ('chats' not in cfg or os.path.exists(cfg['dispatch_record'])):
  assert len(b)==9 and b[3]=='--params'
  params=json.loads(b[4])
  assert params['container_id_type']=='chat' and params['container_id']==cfg['group_id']
  allowed.append(path)
 response_path=cfg['dispatch_record']+'.response.json'
 if os.path.exists(response_path):
  response=json.load(open(response_path));mid=response.get('message_id')
  if mid:allowed.append('/open-apis/im/v1/messages/'+mid)
 assert path in allowed, 'read outside authorized acceptance target'
 assert b[-4:]==['--as','user','--format','json']
elif b in [['--version'],['config','show'],['whoami','--as','user'],['auth','scopes','--json'],['auth','status','--json']]:pass
elif b[:2]==['auth','check']:pass
else:raise Exception('operation outside bounded acceptance')
r=subprocess.run(['/opt/homebrew/bin/lark-cli']+a,capture_output=True)
if is_post:
 summary={'exit_code':r.returncode}
 try:
  result=json.loads(r.stdout if r.returncode==0 else r.stderr)
  summary['ok']=result.get('ok');summary['identity']=result.get('identity')
  summary['message_id']=result.get('data',{}).get('message_id');summary['chat_id']=result.get('data',{}).get('chat_id')
  summary['error_code']=result.get('error',{}).get('code')
 except Exception:summary['response']='unparseable'
 with open(cfg['dispatch_record']+'.response.json','w') as f:json.dump(summary,f)
 os.chmod(cfg['dispatch_record']+'.response.json',0o600)
sys.stdout.buffer.write(r.stdout);sys.stderr.buffer.write(r.stderr)
sys.exit(r.returncode)
`

func authorizedGroupInput(t *testing.T) larkGroupInput {
	t.Helper()
	if runtime.GOOS != "darwin" {
		t.Skip("macOS real group fixture")
	}
	var q larkGroupInput
	b, err := os.ReadFile(os.Getenv("TEAMX_LARK_GROUP_INPUT"))
	if err != nil || strictToolJSON(b, &q) != nil || q.Profile == "" || !strings.HasPrefix(q.GroupID, "oc_") || !strings.HasPrefix(q.ExpectedUserID, "ou_") || q.GroupName == "" || !handlingText(q.Body) || !filepath.IsAbs(q.DispatchRecord) {
		t.Fatal("exact bounded real input required")
	}
	if _, err = os.Stat(q.DispatchRecord); !os.IsNotExist(err) {
		t.Fatal("dispatch record exists or cannot be checked; no second send permitted")
	}

	return q
}

func prepareRealGroupSend(t *testing.T, ctx context.Context, m *roomManager, output string, q larkGroupInput, key string, history bool, notifications *memberLarkInput) (managedPlatform, *lark.Pinned) {
	t.Helper()
	wrapperConfig := map[string]any{"history": history, "profile": q.Profile, "group_id": q.GroupID, "body": q.Body, "key": key, "dispatch_record": q.DispatchRecord}
	if notifications != nil {
		wrapperConfig["chats"], wrapperConfig["messages"] = notifications.Chats, notifications.Messages
		wrapperConfig["start"], wrapperConfig["end"] = notifications.Start, notifications.End
	}
	raw, _ := json.Marshal(wrapperConfig)
	quoted, _ := json.Marshal(string(raw))
	wrapper := filepath.Join(output, "bounded-lark-cli")
	if err := os.WriteFile(wrapper, []byte(fmt.Sprintf(larkGroupRealCLI, string(quoted))), 0700); err != nil {
		t.Fatal(err)
	}
	p := platform.CLIProfile{Version: 1, Executable: wrapper, Profile: q.Profile, Brand: "feishu", CLIVersion: lark.CLIVersion}
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("e", 32), Name: "Isolated real group send", Provider: "lark", URL: lark.Origin("feishu"), CLIProfile: &p})
	c, err := m.verifyPlatform(ctx, managedPlatformRequest{ID: c.ID, Version: c.Version})
	if err != nil || c.Validation.Status != "valid" || c.Validation.Account.ID.Value != q.ExpectedUserID {
		t.Fatal("expected real account verification failed", err)
	}
	account := c.Validation.Account
	pin, err := lark.Pin(ctx, p, account)
	if err != nil {
		t.Fatal(lark.ErrorCode(err))
	}

	t.Cleanup(pin.Close)
	native, err := pin.SendReader().SendGroup(ctx, account, q.GroupID)
	if err != nil || native.Name != q.GroupName {
		t.Fatal("exact joined group preflight failed", lark.ErrorCode(err))
	}
	permission, err := pin.SendPermission(ctx)
	if err != nil || !permission.GroupSendEnabled {
		t.Fatal("send scopes missing", lark.ErrorCode(err))
	}
	// Dry-run the exact native request before scheduling the real Agent.
	dry, err := exec.CommandContext(ctx, "/opt/homebrew/bin/lark-cli", "--profile", q.Profile, "im", "+messages-send", "--chat-id", q.GroupID, "--text", q.Body, "--idempotency-key", key, "--as", "user", "--dry-run", "--format", "json").Output()
	var preview struct {
		OK       bool   `json:"ok"`
		Identity string `json:"identity"`
		Dry      bool   `json:"dry_run"`
		Data     struct {
			Context struct {
				App  string `json:"app_id"`
				User string `json:"user_open_id"`
			} `json:"context"`
		} `json:"data"`
	}
	if err != nil || json.Unmarshal(dry, &preview) != nil || !preview.OK || !preview.Dry || preview.Identity != "user" || "lark:open_id:"+preview.Data.Context.App != account.ID.Namespace || preview.Data.Context.User != q.ExpectedUserID {
		t.Fatal("dry-run identity failed", err)
	}

	return c, pin
}

func runLarkMemberSend(t *testing.T, d *remoteDM, sample *selectionSample, instance string, notificationSend bool) {
	t.Helper()
	q := authorizedGroupInput(t)
	root := os.Getenv("TEAMX_D4B_OUTPUT")
	report := d.proxy.Status().ForRuntime(instance).Report
	if !filepath.IsAbs(root) || report == nil {
		t.Fatal("isolated evidence directory and checked instance required")
	}
	var terminal *os.File
	if instance != "" {
		if notificationSend || report.Agent != "claude" || report.Model != claude.Model || report.Version != claude.Version {
			t.Fatal("expected the approved Claude Code manual send instance")
		}
		var err error
		terminal, err = os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			t.Fatal("manual draft confirmation requires an interactive terminal", err)
		}
		defer terminal.Close()
	} else if report.Agent != "codex" || report.Model != "gpt-6.1-sol" {
		t.Fatal("approved Codex model required")
	}
	actionID := "group-send-2"
	var notices *memberLarkInput
	if notificationSend {
		path := os.Getenv("TEAMX_LARK_NOTIFICATIONS_INPUT")
		data, err := os.ReadFile(path)
		var n memberLarkInput
		if !filepath.IsAbs(path) || err != nil || json.Unmarshal(data, &n) != nil || !n.valid("codex") || n.Model != report.Model || len(n.Chats) != 2 || n.Profile != q.Profile || n.User != q.ExpectedUserID || n.Chats[0] != q.GroupID || n.Names[0] != q.GroupName {
			t.Fatal("expected authorized two-group sample with the send target first")
		}
		notices = &n
		a := platform.AccountIdentity{IdentityScope: platform.IdentityScope{Provider: "lark", Instance: lark.Origin(n.Brand), Tenant: platform.ExternalID{Namespace: "lark:tenant_key", Value: n.Tenant}}, ID: platform.ExternalID{Namespace: "lark:open_id:" + n.App, Value: n.User}}
		group, err := lark.GroupSendTarget(a, q.GroupID)
		if err != nil {
			t.Fatal(err)
		}
		var src platform.SourceRef
		src.Reference.ChatID = group.Object.ID
		src.Reference.Target.ID = platform.ExternalID{Namespace: "lark:message_id:" + n.App, Value: n.Messages[0]}
		actionID = notificationSendID(a, src)
	}
	key := referenceDigest("", d.id, actionID)[:32]
	c, pin := prepareRealGroupSend(t, t.Context(), d.m, t.TempDir(), q, key, true, notices)
	pin.Close()
	entry := d.platformBinding(t, true, true)
	defer func() { d.readBinding(t, false) }()
	save := func() {
		actions, err := d.svc.store.queryActions(d.id, "", "", "")
		if err == nil {
			b, err := json.Marshal(actions)
			if err != nil || os.WriteFile(filepath.Join(root, "actions.json"), b, 0600) != nil {
				t.Error("save actions")
			}
		}
	}
	defer save()
	start := time.Now()
	var expected platform.SourceRef
	if notices != nil {
		sample.labels, sample.other = notices.Names, notices.Texts[1]
		sample.question = fmt.Sprintf("只看飞书「%s」的通知，核对这条测试消息后，在原群发送下面这条文字。先让我核对账号、原消息、群和完整草稿，等我确认后只发一次，再把结果告诉我。\n%s", q.GroupName, q.Body)
		sample.collect = func(t *testing.T, d remoteDM, members []MemberState) lark.State {
			h := &larkHarness{t: t, m: d.m, svc: d.svc, room: roomSummary{RoomIdentity: d.id.RoomIdentity, IsDirect: true}, members: members, c: c}
			d.m.config.environment = []string{"TEAMX_REMOTE_MEMBER_READS=1", "TEAMX_REMOTE_MEMBER_SENDS=1"}
			state := notices.collect(t, d, h, false)
			for _, e := range state.Inbox {
				if e.Message.ID == notices.Messages[0] {
					expected = e.Item.Source
				}
			}
			if notificationSendID(c.Validation.Account, expected) != actionID {
				t.Fatal("unexpected original source")
			}
			return state
		}
		start, _ = sample.start(t, *d)
	} else {
		d.post(t, fmt.Sprintf("请用我绑定的飞书账号，把下面这条总结原样发到「%s」（群 ID %s）。先展示账号、群和完整草稿，等我确认后只发一次，再把结果告诉我。\n%s", q.GroupName, q.GroupID, q.Body))
	}
	waitTaskEnd(t, *d, start, 1)
	room, err := d.svc.store.LoadRoom()
	if err != nil || len(room.Messages) != 2 || room.Messages[1].AuthorMembershipID != d.id.MembershipID {
		t.Fatal("missing sole proposal")
	}
	proposal, ok := parseGroupDraft(room.Messages[1].Text)
	want := groupDraft{Entry: entry, ChatID: q.GroupID, Body: q.Body}
	if notices != nil {
		sample.verify(t, *d, 1)
		store := d.svc.store
		store.mu.Lock()
		saved, e := store.inputSourceLocked(d.id, proposal.sourceRef)
		store.mu.Unlock()
		if e != nil || saved.Location == nil || saved.Source != expected {
			t.Fatal("wrong proposal source")
		}
		want.sourceRef, want.messageID = proposal.sourceRef, notices.Messages[0]
	}
	if !ok || proposal != want || !strings.Contains(room.Messages[1].Text, q.GroupName) || !strings.Contains(room.Messages[1].Text, q.ExpectedUserID) {
		t.Fatal("proposal outside authorized scope")
	}
	if _, err := os.Stat(q.DispatchRecord); !os.IsNotExist(err) {
		t.Fatal("unexpected dispatch before confirmation")
	}
	t.Log("verified exact proposal before approval")
	confirmation := "确认发送"
	if terminal != nil {
		if _, err := fmt.Fprintln(terminal, room.Messages[1].Text); err != nil {
			t.Fatal(err)
		}
		line, err := bufio.NewReader(terminal).ReadString('\n')
		if err != nil || line != "确认发送\n" {
			t.Fatal("draft not confirmed, stopped before dispatch")
		}
		confirmation = strings.TrimSuffix(line, "\n")
	}
	start = time.Now()
	d.post(t, confirmation)
	waitTaskEnd(t, *d, start, 2)
	save()
	room, err = d.svc.store.LoadRoom()
	if err != nil || len(room.Messages) != 4 || room.Messages[3].AuthorMembershipID != d.id.MembershipID {
		t.Error("missing formal send result")
	}
	d.reopenRecovery(t)
	if notices != nil {
		state, err := d.svc.inputStatus(t.Context(), d.id)
		if err != nil || state.Pending != 1 || state.Ready || state.Recovery != nil {
			t.Error("unselected group did not remain unread", err)
		}
	}
	actions, err := d.svc.store.queryActions(d.id, "", "", "")
	if err != nil || len(actions) != 1 {
		t.Fatal("expected one persisted action", err)
	}
	a := actions[0]
	if a.Request.ID != actionID || a.IdempotencyKey != key || a.Request.Input.Body != q.Body || a.Target.Object.ID.Value != q.GroupID || a.Access.Account != c.Validation.Account || a.Request.Authority.RoomSeq != 3 || a.Attempts != 1 {
		t.Fatal("wrong original action")
	}
	// Independent read-only observation with the original profile after restart.
	profile := *c.CLIProfile
	profile.Executable = "/opt/homebrew/bin/lark-cli"
	reader, err := lark.Pin(t.Context(), profile, a.Access.Account)
	if err != nil {
		t.Fatal(lark.ErrorCode(err))
	}
	defer reader.Close()
	ids, err := reader.GroupSendMatches(t.Context(), a.Target, q.Body, a.UpdatedAt)
	t.Log("after restart", a.Status, "attempts", a.Attempts, "matching messages", len(ids))
	if err != nil || len(ids) != 1 || a.Status != "succeeded" || a.Result == nil || a.Result.ResultID.Value != ids[0] {
		t.Fatal("unconfirmed single delivery, do not resend", lark.ErrorCode(err))
	}
}
