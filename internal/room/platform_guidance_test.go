package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Exercise the assembled backend instructions across input contracts. The
// Room determines the execution guidance independently of the saved role.
func TestSharedGuidanceInEffectiveSessionInstructions(t *testing.T) {
	// Actual pre-P3 role snapshots, rather than today's templates, exercise
	// the common boundaries inherited by existing Rooms and new generations.
	data, err := os.ReadFile("testdata/collaboration_roles_pre_p3.json")
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]string
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	if saved["Lead"] == "" || saved["Worker"] == "" {
		t.Fatal("missing frozen roles")
	}
	for _, transport := range []string{"legacy", "cli", "http"} {
		unified := transport != "legacy"
		for _, tc := range []struct {
			role          string
			collaboration bool
		}{
			{assistantInstructions, false},
			{collaborationLeadInstructions, true},
			{collaborationWorkerInstructions, true},
			{"Saved custom role: review changes only when requested.", false},
			{saved["Lead"], true},
			{saved["Worker"], true},
		} {
			role := tc.role
			dir, id := recoveryFixture(t)
			store := openTestStore(t, dir)
			var delivered string
			b := dshBackend{store: store, profile: dshProfile{Instructions: role},
				open: func(_ context.Context, options dsh.Options) (dshComponent, error) {
					delivered = options.Instructions
					return &adapterComponent{}, nil
				}}
			if tc.collaboration {
				b.collaborationLead = MemberIdentity{RoomIdentity: id.RoomIdentity, AgentID: "other", MembershipID: "other-lead"}
			}
			if unified {
				b.inputService = &service{store: store, info: ServiceInfo{RoomIdentity: id.RoomIdentity, ServiceEpoch: "current-service"}}
				b.access, _, _ = accessFixture(t)
				if transport == "http" {
					b.inboxMCP = b.inputService
				}
			}
			// OpenSession must deliver the composed guide through PrepareOpen and
			// Launch.Instructions to the selected factory, including saved roles.
			session, err := b.OpenSession(t.Context(), adapterOptions(store, id))
			if err != nil {
				t.Fatal(err)
			}
			if err := session.Close(t.Context()); err != nil {
				t.Fatal(err)
			}
			// A directory with the right commands but swapped destinations would
			// still pass a presence check. Keep each choice next to its entry.
			for _, route := range []struct{ intent, entry string }{
				{"notifications", `"$TEAMX_CLI" platforms skill --topic notifications`},
				{"grants", `"$TEAMX_CLI" platforms skill --topic tools`},
				{"platforms/selection/ID", `"$TEAMX_CLI" platforms skill --topic selection`},
				{"platforms/connect/ID", `"$TEAMX_CLI" platforms skill --provider PROVIDER --topic configuration`},
				{"关联到本会话", "collaboration link --source-seq"},
				{"Start collaboration", "collaboration launch --help"},
				{"reschedule", "calendar update --help"},
				{"calendar_due", "calendar claim --help"},
				{"calendar_due", "calendar finish --help"},
			} {
				before, _, found := strings.Cut(delivered, route.entry)
				if !found || !strings.Contains(before[strings.LastIndexByte(before, '\n')+1:], route.intent) {
					t.Fatalf("missing route from %q to %q (transport=%s)", route.intent, route.entry, transport)
				}
			}
			for _, contract := range []string{
				`"$TEAMX_CLI" platforms skill`,
				`"$TEAMX_CLI" tools run ENTRY --help`,
				`"$TEAMX_CLI" tools skill ENTRY --topic TOPIC`,
				`"$TEAMX_CLI" policy update --help`,
				"--message \"GUIDANCE\"",
				"Reuse guidance already available",
				"Read the chosen workflow completely without head/tail filters",
				"Connections, notification subscriptions, tool grants and business writes are separate",
				"reuse a verified exact target_ref and valid action contract across turns",
				"A saved target/contract with available guidance needs no discovery or guidance reload",
				"If sending guidance is missing and ENTRY is unknown, discover it once with tools list; never guess an entry",
				"Submit each new intent once with one stable ID and complete content",
				"Latest explicit corrections or revocations win",
				"A later correction or withdrawal supersedes the affected request even within the same batch",
				"Keep the startup card by default",
				"Only an explicit immediate platform start",
				"collaboration launch-status",
				"end grants no deletion",
				"History do not consume",
				"Keep lasting constraints, important progress, verified results and next steps",
				"Use Markdown for all user-visible messages",
				"`[label](https://...)`",
				"Preserve verified URLs exactly",
				"Avoid raw HTML such as `<a>` and `<code>`",
				"do not authorize rewriting it",
				"automatically associates real human answers with explicit reply_to",
				"marks it fulfilled automatically",
				"only when the entry declares a Skill",
				"Bound local tools may have no platform account",
				"actions resolve/execute --tool ENTRY",
				"read the declared sending topic directly",
				"Unknown does not prove success",
				"You may use runtime-provided internal collaboration within your role and authority",
				"Their work cannot stand for another Room member's review, agreement or authorization",
				"send_message communicates with DSH internal agents using runtime-returned Agent IDs",
				"A successful internal send_message does not establish Room publication",
				"do not assume they inherit your complete instructions",
				"## Member role\n\n" + strings.TrimSpace(role),
				"every unresolved requirement",
				"Technical conclusions grant no merge, deployment, tool or control authority",
				"Never replay unknown writes, repeat unchanged rejections or bypass pause/stop/revocation",
				"saved attempts and unknown writes preserve the original ID/body/owner revision and recovery owner",
				"Existing Room roles stay frozen",
				"Use admitted Assignment status and original receipts, never private Room/configuration files",
			} {
				if !strings.Contains(delivered, contract) {
					t.Fatalf("missing shared guidance %q (transport=%s)", contract, transport)
				}
			}
			for _, detail := range []string{
				"message --help",
				"question --help and publish_question --help",
				"original author, returned refs and exact Assignment",
				"Independent checks use the exact version in your own legal Workspace",
				"submit_delivery --help",
				"collaboration_attention_required",
			} {
				if strings.Contains(delivered, detail) != tc.collaboration {
					t.Fatalf("wrong collaboration guidance %q (collaboration=%t)", detail, tc.collaboration)
				}
			}
			// Workflow mechanics belong to the directly routed resources; check
			// the final factory delivery, including saved roles and both transports.
			for _, detail := range []string{"platforms member notifications --platform-id", "selection start directly", "Feishu availability expires after 60 seconds", "Application gaps, user OAuth gaps", "subtask_merge_mode=auto", "calendar --help"} {
				if strings.Contains(delivered, detail) {
					t.Fatalf("unexpected procedure or directory in fixed instructions: %q", detail)
				}
			}
			t.Logf("transport=%s role_bytes=%d final_instructions_bytes=%d", transport, len(role), len(delivered))
			if strings.Count(delivered, "# TeamX agent guide") != 1 || strings.Count(delivered, "Calendar tasks in direct conversations") != 1 {
				t.Fatal("duplicated public guide")
			}
			sections := []string{"# TeamX agent guide", "# DSH internal collaboration and the TeamX Room", "## Session identity", "## Member role"}
			previous := -1
			for _, section := range sections {
				position := strings.Index(delivered, section)
				if strings.Count(delivered, section) != 1 || position <= previous {
					t.Fatal("missing, duplicated or out-of-order Session guidance", section)
				}
				previous = position
			}
			if strings.Contains(delivered, "Do not delegate or manage members") || strings.Contains(delivered, "no authority to delegate") || strings.Contains(dshAgentGuide, "send_message") {
				t.Fatal("conflicting delegation ban or backend details in shared guide")
			}
			if unified && (!strings.Contains(delivered, "matters source --source SOURCE_REF") || !strings.Contains(delivered, "--cursor") || strings.Contains(delivered, "Inbox entries have type")) {
				t.Fatal("stream source recovery guidance missing or legacy batch guidance leaked")
			}
			// Capability instructions remain conditional for all role snapshots.
			opts := adapterOptions(store, id)
			ref := sessionReference{Directory: filepath.Base(dshStateDir(opts.StatePath))}
			for _, enabled := range []bool{false, true} {
				cap := computerCapability{Enabled: enabled, Provider: "fixture", ContractDigest: "fixture-contract"}
				if err := store.save(computerSnapshotPath(opts, ref.Directory), cap, maxPrivateFileBytes); err != nil {
					t.Fatal(err)
				}
				b.recover = true
				options, err := b.componentOptions(opts, ref)
				if err != nil || !options.ResumeFrozenInstructions || (strings.Count(options.Instructions, computerAgentGuide) == 1) != enabled || (options.CapabilityDigest != "") != enabled {
					t.Fatal("changed Computer/frozen recovery contract", transport, enabled, err)
				}
				if !strings.Contains(options.Instructions, "## Member role\n\n"+strings.TrimSpace(role)) {
					t.Fatal("rewrote saved role during recovery")
				}
			}
		}
	}
}

func TestPlatformSkillTopicHelpNeedsNoService(t *testing.T) {
	var out, errs bytes.Buffer
	if err := runPlatformConnectWithClient(t.Context(), []string{"skill", "--help"}, &out, &errs, func(string) string {
		t.Fatal("skill help read bound context")
		return ""
	}, nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--topic notifications", "--topic tools", "--topic selection", "Omit --topic", "No prior connection or tool binding"} {
		if !strings.Contains(out.String(), want) {
			t.Fatal("skill help missing task entry", want, out.String())
		}
	}
}

func TestEntrySkillUsesExactAccountForRootActions(t *testing.T) {
	for _, provider := range []string{"lark", "gitlab", "scion"} {
		entry := provider + "-selected-account"
		data, err := defaultPlatformCatalog().ReadToolSkill(provider, entry, "", false)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		if strings.Contains(text, "tools run "+provider+" ") || strings.Contains(text, "--tool "+provider+" ") || strings.Contains(text, "tools run "+entry+" actions") || strings.Contains(text, "mr note create") {
			t.Fatal("Skill recommends an alias or a parallel send path", provider)
		}
		if provider == "lark" && (!strings.Contains(text, "actions resolve --tool "+entry) || !strings.Contains(text, "actions execute --tool "+entry)) {
			t.Fatal("root action examples lost the exact account", provider)
		}
	}
}

// The fixed guide routes directly here. Each returned resource must retain the
// relevant safety/recovery contract without a preliminary common-resource read.
func TestTaskGuidanceKeepsRecoveryAndReuseContracts(t *testing.T) {
	for _, topic := range []string{"", "notifications", "tools", "selection"} {
		data, err := defaultPlatformCatalog().ReadPlatformSkill(topic, nil)
		if err != nil {
			t.Fatal(err)
		}
		text := string(data)
		want := []string{"latest human corrections and revocations", "cancelled intent"}
		switch topic {
		case "notifications":
			want = append(want, "Do not first read member get/status", "completed save needs no acknowledge or extra get", "--source-seq ORIGINAL_SEQ", "never retry unknown work under a new source or ID")
		case "tools":
			want = append(want, "Do not first read member get/status", "only saved grants", "--binding-revision N", "--action message.send_self", "user_authorization_required", "completed save needs no acknowledge or extra get", "never retry unknown work under a new source or ID", "platforms skill --provider PROVIDER --topic configuration")
		case "selection":
			want = append(want, "--notify inbox", "--message \"GUIDANCE\"", "Do not send a second message", "end the turn without waiting for clicks", "original human request, latest intent", "continuation.handled_version", "--result-version RESULT_VERSION", "Do not read member configuration", "draft.workspace", "provider configuration guidance only if missing", "selection update --help", "terminal")
		default:
			want = append(want, "--message \"GUIDANCE\"", "without a separate `send`", "source/tool customization", "observed versions", "platforms skill --provider lark --topic configuration", "platforms skill --provider gitlab --topic configuration", "platforms skill --provider scion --topic configuration")
		}
		for _, contract := range want {
			if !strings.Contains(text, contract) {
				t.Fatalf("platform topic %q lost recovery contract %q", topic, contract)
			}
		}
	}
	for _, topic := range []string{"", "managed-send"} {
		data, err := defaultPlatformCatalog().ReadToolSkill("gitlab", "gitlab-selected-account", topic, false)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Join(strings.Fields(strings.ReplaceAll(string(data), "gitlab-selected-account", "ENTRY")), " ")
		for _, contract := range []string{"do not discover ENTRY or reload the Skill", "omit --tool if the exact entry is unknown", "no preliminary native", "actions read --id ORIGINAL_ID", "Never change ID, account or CLI to resend uncertain work", "never send a subset or fall back to text", "question grants do not authorize images", "room_seq/reason and current policy_token", "for image-only omit body", "not_applied", "two service attempts", "Discussion replies follow their returned retry policy", "block dependent completion", "operation, input and authority are top-level fields", "authority.room_seq is the sending instruction, not the image's source message_seq"} {
			if !strings.Contains(text, contract) {
				t.Fatalf("GitLab topic %q lost recovery contract %q", topic, contract)
			}
		}
	}
}

func TestPlatformSetupProviderRoutesRemainCompleteAndBounded(t *testing.T) {
	catalog := defaultPlatformCatalog()
	for _, provider := range []string{"gitlab", "lark", "scion"} {
		data, err := catalog.ReadPlatformSkillForProvider("configuration", provider, nil)
		if err != nil {
			t.Fatal(provider, err)
		}
		for _, boundary := range []string{"latest human corrections and revocations", "cancelled intent", "--message \"GUIDANCE\""} {
			if !strings.Contains(string(data), boundary) {
				t.Fatal(provider, boundary)
			}
		}
		if provider == "lark" {
			for _, contract := range []string{"60 seconds", "Unchecked is not ready", "image.upload", "unsupported host cannot send", "“只接收这个群”", "“群只接收这个群，其他设置保留”", "--private-enabled false"} {
				if !strings.Contains(string(data), contract) {
					t.Fatal("provider workflow lost", contract)
				}
			}
		}
		t.Logf("provider=%s setup_bytes=%d", provider, len(data))
	}
	root, err := catalog.ReadPlatformSkill("", nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(root), "Unchecked is not ready") {
		t.Fatal("unfiltered root still aggregates provider procedures")
	}
	t.Logf("shared setup and provider routes bytes=%d", len(root))
}

func TestPlatformMemberHelpFocusesOnRequestedCommand(t *testing.T) {
	for _, action := range []string{"get", "notifications", "tool", "status"} {
		t.Run(action, func(t *testing.T) {
			var out, errs bytes.Buffer
			if err := runPlatformMemberCLI(t.Context(), []string{"member", action, "--help"}, &out, &errs, func(string) string { t.Fatal("help read execution environment"); return "" }, nil); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out.String(), "teamx platforms member "+action) || strings.Contains(out.String(), "PKCE") || strings.Contains(out.String(), "connect start") {
				t.Fatal("unfocused help", out.String())
			}
			if action == "notifications" {
				for _, flag := range []string{"--enabled", "--notification-version", "--provider", "--help-all"} {
					if !strings.Contains(out.String(), flag) {
						t.Fatal("missing customization field", flag)
					}
				}
			}
		})
	}
}

func TestToolSkillTopicHelpNeedsNoService(t *testing.T) {
	for _, args := range [][]string{{"skill", "--help"}, {"skill", "gitlab-exact-account", "--help"}} {
		var out, errs bytes.Buffer
		if err := runToolsWithClient(t.Context(), args, nil, &out, &errs, func(string) string { t.Fatal("help read bound context"); return "" }, nil); err != nil {
			t.Fatal(err)
		}
		out.Reset()
		if err := runCLIWithCatalog(t.Context(), append([]string{"tools"}, args...), nil, &out, &errs, func(string) string { t.Fatal("top-level help read credentials or binding"); return "" }, nil); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{"--topic TOPIC", "Omit --topic", "exact tool binding", "Unknown or unsupported"} {
			if !strings.Contains(out.String(), want) {
				t.Fatal("help missing resource contract", want, out.String())
			}
		}
	}
}
