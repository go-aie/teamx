package room

import (
	"context"
	"encoding/json"
	"testing"
	"testing/synctest"
	"time"
)

func TestAskQuestionAndAnswerContracts(t *testing.T) {
	no := false
	for _, tc := range []struct {
		args   []string
		answer askAnswer
		want   string
	}{
		{[]string{"--confirm", "继续？"}, askAnswer{Confirm: &no}, `{"status":"answered","value":false}`},
		{[]string{"周期？", "--options", "每天, 每周"}, askAnswer{Choices: []string{"每天"}}, `{"status":"answered","value":"每天"}`},
		{[]string{"主题？", "--multiple", "--options", "客户,产品"}, askAnswer{Choices: []string{"产品", "客户"}}, `{"status":"answered","value":["产品","客户"]}`},
		{[]string{"--credential", "TEST_KEY"}, askAnswer{Cancel: true}, `{"status":"cancelled"}`},
	} {
		q, err := parseAsk(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		result, err := (askView{askQuestion: q}).validateAnswer(tc.answer)
		b, _ := json.Marshal(result)
		if err != nil || string(b) != tc.want {
			t.Fatal(tc.args, string(b), err)
		}
	}
	for _, args := range [][]string{{}, {"主题？"}, {"--confirm", "yes", "--options", "a,b"}, {"--multiple", "pick"}, {"pick", "--options", "a,a"}, {"--credential", "NAME", "value"}, {"--credential", "NAME", "--confirm"}} {
		if _, err := parseAsk(args); err == nil {
			t.Fatal("accepted invalid question", args)
		}
	}
	if (askQuestion{Kind: "text", Question: "主题？"}).valid() {
		t.Fatal("accepted open-ended card via API")
	}
	for _, kind := range []string{"single", "multiple", "credential", "confirm"} {
		v := askView{askQuestion: askQuestion{Kind: kind, Options: []string{"a", "b"}}}
		for _, a := range []askAnswer{{}, {Choices: []string{"a", "a"}}, {Choices: []string{"c"}}, {Confirm: &no, Secret: "secret"}, {Secret: "secret", Cancel: true}} {
			if _, err := v.validateAnswer(a); err == nil {
				t.Fatal("accepted invalid answer", kind)
			}
		}
	}
}

func TestAskExpiryClosesCardWithoutAnswer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := new(service)
		input := &inputMCPBinding{ctx: context.Background(), inputSession: &inputSession{}}
		room := historyRoom(2, "Continue")
		room.ClearedThrough, room.Messages = 1, room.Messages[1:]
		room.Members[0].ReadThrough = 2
		id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
		v := askView{MemberIdentity: id, SourceSeq: 2, SourceAuthor: humanCaller.Author, OperationID: "ask.expiring", askQuestion: askQuestion{Kind: "confirm", Question: "Proceed?"}}
		start := time.Now()
		result, err := s.waitForAsk(t.Context(), input, v)
		if err != nil || result.Status != "expired" || result.Value != nil || time.Since(start) != 5*time.Minute || len(s.asks.pending) != 0 {
			t.Fatal(result, err, time.Since(start), len(s.asks.pending))
		}
		views := s.asks.views(room, humanCaller.ID)
		if len(views) != 1 || views[0].Result == nil || views[0].Result.Status != "expired" {
			t.Fatal("expired question disappeared")
		}
		room.Members[0].MembershipID = "replacement"
		if len(s.asks.views(room, humanCaller.ID)) != 0 {
			t.Fatal("receipt transferred to a different membership")
		}
	})
}
