//go:build e2e

package room

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestPersonalSpaceIdentitySetupBrowser(t *testing.T) {
	if os.Getenv("TEAMX_SPACE_IDENTITY_BROWSER") != "1" {
		t.Skip("optional Chromium acceptance of automatic User/Space registration")
	}
	endpoint, _ := startPersonalSetupServer(t, t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	script := `
 const {chromium}=require('playwright'),assert=require('node:assert/strict');
 (async()=>{const browser=await chromium.launch({headless:true});try{
  const page=await browser.newPage(),errors=[];page.on('pageerror',e=>errors.push(e.message));
  await page.goto(process.argv[1]);await page.locator('#model-form').waitFor({state:'visible'});
  assert.equal(await page.locator('#login').isVisible(),false);
  const session=await page.evaluate(()=>fetch('/v1/access/session').then(r=>r.json()));
  assert.match(session.user_id,/^owner_[a-f0-9]{32}$/);assert.match(session.space_id,/^[a-f0-9]{32}$/);
  assert.equal(session.operator,session.user_id);assert.equal(session.login_enabled,false);
  const scoped=await page.evaluate(id=>fetch('/v1/spaces/'+id+'/setup').then(r=>r.status),session.space_id);
  assert.equal(scoped,200);
  const foreign=await page.evaluate(()=>fetch('/v1/spaces/other/setup').then(r=>r.status));assert.equal(foreign,403);
  await page.reload();await page.locator('#model-form').waitFor({state:'visible'});
  assert.deepEqual(await page.evaluate(()=>fetch('/v1/access/session').then(r=>r.json())),session);
  assert.deepEqual(errors,[]);
 }finally{await browser.close()}})().catch(e=>{console.error(e);process.exit(1)});`
	command := exec.CommandContext(ctx, "node", "-e", script, endpoint)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Chromium registration/setup: %v\n%s", err, output)
	}
}

func TestHostedSpaceEntryBrowser(t *testing.T) {
	if os.Getenv("TEAMX_SPACE_IDENTITY_BROWSER") != "1" {
		t.Skip("optional Chromium acceptance of hosted authentication and first use")
	}
	local, admin := localAccountServer(t, t.TempDir())
	account := issueAccount(t, local, admin, userManagementInput{Action: "create", Name: "alice"})
	localHTTP := httptest.NewTLSServer(local)
	defer localHTTP.Close()
	local.access.public = localHTTP.URL

	remote := renewableHost(t, t.TempDir(), newRenewableProviderFixture(), "")
	remoteHTTP := httptest.NewTLSServer(remote)
	defer remoteHTTP.Close()
	remote.access.public = remoteHTTP.URL
	remote.access.login.origin = remoteHTTP.URL
	remote.access.login.callback = remoteHTTP.URL + externalCallbackPath
	remote.access.config.Deployment.Model = gatewayDefaultsForTest()
	gateway := &oauthModelGatewayFixture{}
	remote.access.gateway = gateway
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	script := `const {chromium}=require("playwright"),assert=require("node:assert/strict");
(async()=>{const browser=await chromium.launch({headless:true});try{
 for(const [i,base] of process.argv.slice(1).entries()){
  const page=await browser.newPage({ignoreHTTPSErrors:true,viewport:i?{width:390,height:844}:{width:1280,height:800}});
  const errors=[],writes=[];
  page.on("pageerror",e=>errors.push(e.message));
  page.on("request",r=>{if(r.method()==="POST")writes.push(new URL(r.url()).pathname)});
  await page.goto(base);
  if(!i){
   // A login-only client can follow the root redirect without starting work.
   const status=await page.evaluate(token=>fetch("/v1/access/login",{
    method:"POST",headers:{"Content-Type":"application/json"},body:JSON.stringify({token})
   }).then(r=>r.status),process.env.TEAMX_TEST_ACCOUNT);
   assert.equal(status,200);
   await page.goto(base);
   await page.locator("#enter-space").waitFor();
   assert.deepEqual(await page.evaluate(()=>fetch("/v1/spaces").then(r=>r.json()).then(d=>d.spaces)),[]);
   await page.locator("#logout").click();
  }else{
   await page.route("https://opencsg.example/**",route=>{
    const params=new URL(route.request().url()).searchParams;
    const url=new URL(params.get("redirect_uri"));
    url.searchParams.set("state",params.get("state"));url.searchParams.set("code","bob");
    return route.fulfill({status:303,headers:{location:url.href}});
   });
  }
  const destination=page.locator(i?'#room-list [data-default-assistant="true"]':"#api-key");
  async function login(){
   if(i) await page.locator("#sso-login-submit").click();
   else {
    await page.locator("#token").fill(process.env.TEAMX_TEST_ACCOUNT);
    await page.locator("#login-submit").click();
   }
   await destination.waitFor();
  }
  await login();
  const dir=await page.evaluate(()=>fetch("/v1/spaces").then(r=>r.json()));
  assert.equal(dir.spaces.length,1);
  assert.equal(dir.spaces[0].id,dir.default_space_id);
  assert.equal(dir.spaces[0].runtime_state,i?"ready":"setup_required");
  const path="/s/"+dir.default_space_id+"/";
  await page.context().clearCookies();
  await page.goto(base);
  await login();
  assert.ok(new URL(page.url()).pathname.startsWith(path));
  await page.goto(base+path);
  await destination.waitFor();
  assert.ok(new URL(page.url()).pathname.startsWith(path));
  assert.equal(writes.filter(p=>p.endsWith("/access/enter-space")).length,1);
  assert.equal(writes.filter(p=>p.endsWith("/setup/gateway")).length,i);
  assert.deepEqual(errors,[]);
  await page.close();
 }
}finally{await browser.close()}})().catch(e=>{console.error(e);process.exit(1)});`
	cmd := exec.CommandContext(ctx, "node", "-e", script, localHTTP.URL, remoteHTTP.URL)
	cmd.Env = append(os.Environ(), "TEAMX_TEST_ACCOUNT="+account.Token)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium hosted entry: %v\n%s", err, out)
	}
	if gateway.calls.Load() != 1 {
		t.Fatal("unexpected Hub calls", gateway.calls.Load())
	}
}
