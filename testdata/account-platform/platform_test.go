package accountplatform

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	platformtools "github.com/go-aie/teamx/platform/account"
)

func TestBoundedNativePaginationAndStrictQuery(t *testing.T) {
	native := Endpoint{Provider: "controlled"}
	profile := Profile("controlled", "alice")
	account := native.Verify(context.Background(), "https://accounts.invalid", profile).Account
	for _, limit := range []int{1, 2, 3} {
		var all []string
		cursor := ""
		for pages := 0; pages < 4; pages++ {
			raw, _ := json.Marshal(Query{Cursor: cursor, Limit: limit})
			q := json.RawMessage(raw)
			data, err := native.Messages(context.Background(), profile, account, platformtools.MessageReadRequest{Messages: &q})
			if err != nil {
				t.Fatal(err)
			}
			var page struct {
				Messages []string `json:"messages"`
				Next     string   `json:"next"`
				Complete bool     `json:"complete"`
			}
			if json.Unmarshal(data, &page) != nil || len(page.Messages) > limit {
				t.Fatal(string(data))
			}
			all = append(all, page.Messages...)
			cursor = page.Next
			if page.Complete {
				if cursor != "" {
					t.Fatal("complete page has a cursor")
				}
				break
			}
		}
		if !reflect.DeepEqual(all, []string{"alice/one", "alice/two", "alice/three"}) || cursor != "" {
			t.Fatal(limit, all, cursor)
		}
	}
	for _, body := range []string{`{"limit":0}`, `{"limit":4}`, `{"limit":2,"cursor":"foreign"}`, `{"limit":2,"unknown":true}`, `{"limit":2} {}`} {
		raw := json.RawMessage(body)
		if _, err := native.Messages(context.Background(), profile, account, platformtools.MessageReadRequest{Messages: &raw}); err == nil {
			t.Fatal("invalid native query accepted", body)
		}
	}
}

func TestNotificationConfigAndStoredInputAreStrict(t *testing.T) {
	for _, raw := range []string{`null`, `{"schema":1,"platform_id":"account","target":{"mode":"inbox","agent_id":"a","membership_id":"11111111111111111111111111111111"},"enabled":true,"interval_seconds":3,"unknown":1}`, `{"schema":2}`, `{"schema":1} {}`} {
		if _, err := decodeConfig([]byte(raw)); err == nil {
			t.Fatal("accepted invalid config", raw)
		}
	}
	c := codec{"controlled"}
	if _, err := c.Decode(1, []byte(`{"unknown":true}`)); err == nil {
		t.Fatal("invalid saved input accepted")
	}
}
