//go:build e2e

package room

import (
	"context"
	"os"
	"os/exec"
	"testing"
	"time"

	gitlabextension "github.com/go-aie/teamx/builtin/platforms/gitlab"
	scionextension "github.com/go-aie/teamx/builtin/platforms/scion"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
)

// Actual Chromium, TeamX HTTP and send receipts; no model or remote platform.
func TestSelectedPlatformGuidanceBrowser(t *testing.T) {
	if os.Getenv("TEAMX_CONNECT_BROWSER") != "1" {
		t.Skip("optional local Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	selected, err := extension.Compose(gitlabextension.Extension(), scionextension.Extension())
	if err != nil {
		t.Fatal(err)
	}
	withoutLark, err := extensions.Catalog(selected)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		catalog  *platforms.Catalog
		disabled bool
	}{{"full", defaultPlatformCatalog(), false}, {"without-lark", withoutLark, false}, {"disabled", withoutLark, true}, {"empty", emptyPlatformCatalog(), false}} {
		t.Run(tc.name, func(t *testing.T) {
			m := directTestManager(t, t.TempDir(), testTeamDefinition(t).Runtime)
			m.platformCatalog = tc.catalog
			if tc.disabled {
				m.config.setApplicationSource("gitlab", gitlaboauth.Disabled{})
			}
			m.factory = controlledActivationFactory(nil, nil)
			room := createDirectConversation(t, m, directSelection("guidance-browser"))
			openRoomOK(t, m, room, "guidance-open")
			server := browserTestServer(t, m)
			defer server.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			script := `const {chromium}=require('playwright'),assert=require('node:assert/strict');
(async()=>{const browser=await chromium.launch({headless:true});try{
 const page=await browser.newPage({viewport:{width:1280,height:900}}),errors=[];page.on('pageerror',e=>errors.push(e.message));page.setDefaultTimeout(10000);
 const endpoint=process.argv[1];
 await page.route(/\/s\/[a-f0-9]{32}\//,route=>{const url=new URL(route.request().url());url.pathname=url.pathname.replace(/^\/s\/[a-f0-9]{32}/,'');return route.continue({url:url.href});});
 await page.goto(endpoint);
 await page.locator('#room-list [data-direct="true"] .room-choice').click();
 await page.waitForFunction(()=>!document.querySelector('#message-input').readOnly && document.querySelector('#connection').textContent==='服务已连接');
 const snapshot=await page.evaluate(async()=>await(await fetch('/v1/ui')).json());
 const expected=snapshot.platform_guidance.filter(p=>p.allowed && p.onboarding);
 assert.deepEqual(await page.locator('#platform-suggestion-actions button').allTextContents(),expected.map(p=>p.onboarding.label));
 assert.equal(await page.locator('#platform-suggestions').isVisible(),!!expected.length);
 assert.equal(await page.locator('#messages .message').count(),0);
 if(expected.length){
  for(const width of [1280,390]){await page.setViewportSize({width,height:900});assert.equal(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),true);}
  await page.locator('#message-input').fill('Keep my draft');await page.locator('#platform-suggestion-actions button').first().click();
  assert.equal(await page.locator('#message-input').inputValue(),'Keep my draft');assert.equal(await page.locator('#messages .message').count(),0);
  await page.locator('#message-input').fill('');
  const sent=page.waitForResponse(r=>new URL(r.url()).pathname.endsWith('/v1/send') && r.request().method()==='POST');
  await page.locator('#platform-suggestion-actions button').first().click();const response=await sent;assert.equal(response.status(),200);
  assert.equal(response.request().postDataJSON().text,expected[0].onboarding.request);
  await page.locator('#platform-suggestions').waitFor({state:'hidden'});
 }
 assert.deepEqual(errors,[]);console.log('selected guidance browser passed: '+JSON.stringify(snapshot.platform_guidance.map(p=>({provider:p.provider,allowed:p.allowed}))));
}finally{await browser.close();}})().catch(e=>{console.error(e);process.exit(1);});`
			output, err := exec.CommandContext(ctx, "node", "-e", script, server.URL).CombinedOutput()
			if err != nil {
				t.Fatalf("Chromium: %v\n%s", err, output)
			}
			t.Log(string(output))
		})
	}
}
