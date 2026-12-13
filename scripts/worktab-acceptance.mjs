// Run from the repository root. Chrome automation installs/observes the
// extension and simulates the user. Only the native host sends work commands.
import assert from "node:assert/strict";
import {execFileSync} from "node:child_process";
import {link, mkdir, mkdtemp, rm, writeFile, readFile, cp} from "node:fs/promises";
import http from "node:http";
import net from "node:net";
import {createRequire} from "node:module";
import {join, resolve} from "node:path";
import {createInterface} from "node:readline";
import {setTimeout as delay} from "node:timers/promises";
import {conversationFixture} from "./conversation-ui-fixture.mjs";

const {chromium} = createRequire(resolve("packaging/verifier/package.json"))("playwright");
let extension = resolve("internal/computer/browser/extension");
const id = "lecldnppbjlpldknihppgdpeflojlpda";
const base = "chrome-extension://" + id + "/";
const downloads = process.argv.includes("--downloads");
const createdDownloads = [];
const headless = process.argv.includes("--headless");
const baiduFixture = process.argv.includes("--baidu-fixture");
const baidu = baiduFixture || process.argv.includes("--baidu");
const https = process.argv.includes("--https");
const manual = process.argv.includes("--manual-install");
assert.ok(!(manual && headless));

let slowRequested;
const {server, errors} = conversationFixture({memberModelOnly: true});
const site = http.createServer((req, res) => {
  if (downloads && req.url === "/file.txt") {if(!req.headers.cookie?.includes("fixture=loggedin")){res.statusCode=401;return res.end();}res.setHeader("Content-Type","text/plain");return res.end("TEAMX_VERIFIED_DOWNLOAD");}
  if (downloads && req.url === "/slow.txt") {slowRequested?.();return setTimeout(()=>res.end("LATE DOWNLOAD"),1500);}
  if (downloads && req.url === "/huge.txt") return res.end("x".repeat(5*1024*1024+1));
  if (downloads && req.url === "/download") return res.end(`<h1>Download fixture</h1><a download="fixture.txt" href="/file.txt">download file</a><a download="huge.txt" href="/huge.txt">oversized</a><a download="escape.txt" href="${app}">outside</a><a download="../escape.txt" href="/file.txt">path escape</a><a download="run.sh" href="/file.txt">executable</a><a download="redirect.txt" href="/redirect">redirect</a><a download="slow.txt" href="/slow.txt">slow download</a>`);

  if (req.url === "/search-form") {
    res.setHeader("Content-Type", "text/html; charset=utf-8");
    return res.end(`<form action="/results"><input name="wd" autocomplete="on"><input name="q" autocomplete="username">
      <input type="hidden" name="token" value="secret"><input type="submit" value="搜索">
      <button formaction="${app}">outside</button><button formmethod="post">post</button></form>`);
  }
  if (req.url.startsWith("/results?")) return res.writeHead(200, {"Content-Type":"text/html"}).end("<h3>Search result</h3>");
  if (req.url === "/redirect") {
    res.writeHead(302, {Location: app});
    return res.end();
  }
  if (req.url === "/login") res.setHeader("Set-Cookie", "fixture=loggedin; HttpOnly; SameSite=Strict");
  res.setHeader("Content-Type", "text/html; charset=utf-8");
  res.end(`<h1>${req.headers.cookie?.includes("fixture=loggedin") ? "session-ok" : "guest"}</h1>
    <input aria-label="query"><button type="button">copy</button><output></output>
    <input type="password" value="secret"><input hidden value="hidden"><button type="submit">submit</button>
    <script>
    window.log = [];
    document.querySelector("button").onclick = () => {
      const value = document.querySelector("input").value;
      log.push(value);
      document.querySelector("output").textContent = value;
    };
    </script>`);
});

const service = net.createServer();
const root = await mkdtemp("/tmp/teamx-worktab-");
let ctx, app, origin;
const listen = (server, ...args) => new Promise((resolve, reject) =>
  server.once("error", reject).listen(...args, resolve));

async function checkPresence(expected) {
  for (let attempt=0;attempt<40;attempt++) {
    const result = execFileSync("python3", ["-c", `import fcntl,sys
f=open(sys.argv[1],"a")
try: fcntl.flock(f,fcntl.LOCK_EX|fcntl.LOCK_NB)
except BlockingIOError: print("connected")`, join(root,"status-worktab-2.lock")]);
    if ((result.toString().trim()==="connected") === expected) return;
    await delay(100);
  }
  throw Error("Unexpected Chrome presence, expected "+expected);
}

async function install() {
  if ((downloads && headless) || baidu) {
    const copy = join(root,"extension");await cp(extension,copy,{recursive:true});extension=copy;
    const manifest=JSON.parse(await readFile(join(copy,"manifest.json"),"utf8"));
    if (baidu) manifest.host_permissions.push("https://www.baidu.com/*");
    else manifest.permissions.push("downloads");
    if (downloads) delete manifest.optional_permissions;
    await writeFile(join(copy,"manifest.json"),JSON.stringify(manifest));
  }
  const profile = join(root, "profile");
  const hosts = join(profile, "NativeMessagingHosts");
  await mkdir(hosts, {recursive: true});
  const path = join(root, "native");
  execFileSync("go", ["build", "-o", path, "./internal/computer/browser/native"]);
  const name = "com.teamx.worktab";
  await writeFile(join(hosts, name + ".json"), JSON.stringify({
    name, description: "TeamX isolated work tab", path, type: "stdio", allowed_origins: [base],
  }));
  const probe = join(root, "teamx-worktab-status");
  await link(path, probe);
  await writeFile(join(hosts, name + ".status.json"), JSON.stringify({
    name: name + ".status", description: "TeamX status", path: probe, type: "stdio", allowed_origins: [base],
  }));
  await listen(service, join(root, "service.sock"));
  await listen(server, 0, "127.0.0.1");
  await listen(site, 0, "127.0.0.1");
  app = "http://127.0.0.1:" + server.address().port + "/";
  origin = "http://127.0.0.1:" + site.address().port;
  ctx = await chromium.launchPersistentContext(profile, {
    channel: "chrome", headless, ignoreDefaultArgs: ["--disable-extensions"],
    args: manual ? [] : ["--enable-unsafe-extension-debugging"],
  });
  ctx.setDefaultTimeout(5000);
  const browser = ctx.browser();
  console.log("Chrome", browser.version(), {headless, manual});
  const cdp = await browser.newBrowserCDPSession();
  if (manual) {
    const manager = ctx.pages()[0];
    console.log("在隔离窗口打开开发者模式，选择「加载已解压的扩展程序」并选取", extension);
    await manager.goto("chrome://extensions/");
    await manager.locator("extensions-item#" + id).waitFor({timeout: 120000});
  } else {
    assert.equal((await cdp.send("Extensions.loadUnpacked", {path: extension})).id, id);
  }
  await checkPresence(true);
  const {processInfo} = await cdp.send("SystemInfo.getProcessInfo");
  return processInfo.find(p => p.type === "browser").id;
}

async function receive(stream) {
  const timeout = AbortSignal.timeout(11000);
  return Promise.race([stream.next(), new Promise((_, reject) =>
    timeout.addEventListener("abort", () => reject(Error("native message timeout"))))]);
}

async function connect(control, write, download = false, minutes = 0) {
  await control.bringToFront();
  await control.reload();

  const pending = new Promise(resolve => service.once("connection", resolve));
  await control.locator("#connect").click();
  const socket = await Promise.race([pending, delay(4000, null, {ref:false})]);
  assert.ok(socket, "no native connection: " + await control.locator("#status").innerText());
  const stream = createInterface({input: socket})[Symbol.asyncIterator]();
  const next = async () => {
    const reply = await receive(stream);
    assert.ok(!reply.done, "Chrome work tab disconnected before receipt");
    return JSON.parse(reply.value);
  };
  socket.write(JSON.stringify({request:"fixture A\nspace A",site:origin, identity:"membership-A",minutes})+"\n");
  await control.locator("#duration").waitFor();
  await control.waitForFunction(async () => await chrome.action.getBadgeText({}) === "!", null, {timeout:5000});
  assert.equal(await control.locator("#member").innerText(), "fixture A");
  await control.locator("#request-details summary").click();
  assert.equal(await control.locator("#identity").innerText(), "space A");
  assert.equal(await control.locator("#duration").inputValue(),String(minutes));
  await control.locator("#write").setChecked(write);
 await control.locator("#download").setChecked(download);
  await control.locator("#grant button").first().click();
  const ready = await next();
  await control.waitForFunction(async () => await chrome.action.getBadgeText({}) === "", null, {timeout:5000});
  assert.deepEqual(ready, {event: "ready", worktab:"2", grant: ready.grant, site: origin, write, download,...(minutes && !download ? {minutes} : {})});
  assert.ok(ready.grant);
  let seq = 0;
  return {
    grant: ready.grant, socket, next,
    async call(op, args = {}) {
      socket.write(JSON.stringify({grant: ready.grant, seq: ++seq, op, ...args}) + "\n");
      const reply = await next();
      assert.equal(reply.seq, seq);
      delete reply.seq;
      return reply;
    },
    async ended() { assert.equal((await receive(stream)).done, true); },
  };
}

async function runTimed() {
  const control=ctx.pages()[0];
  await control.goto(base+"control.html");
  for (const mode of ["reuse","member","site","write","download","revoke","expire"]) {
    const t=await connect(control,false,false,mode==="member"?120:30);
    const send=msg=>t.socket.write(JSON.stringify(msg)+"\n");
    assert.ok((await t.call("open",{url:origin+"/first"})).ok);
    send({event:"finish",grant:t.grant});
    assert.deepEqual(await t.next(),{event:"idle",grant:t.grant});
    await control.locator("#status").getByText(/等待下回合/).waitFor();
    if (mode==="revoke") {
      await control.locator("#stop").click();
    } else {
      if (mode==="expire") {
        const worker=ctx.serviceWorkers().find(w=>w.url().endsWith("/worker.mjs"));
        await worker.evaluate(()=>{globalThis.realNow=Date.now;Date.now=()=>realNow()+31*60000});
      }
      send({request:"fixture B",reuse:true,identity:mode==="member"?"membership-B":"membership-A",
        site:mode==="site"?"https://example.org":origin,access:["write","download"].includes(mode)?mode:"read"});
      if(mode==="reuse"){
        const ready=await t.next();
        assert.equal(ready.event,"ready");
        assert.notEqual(ready.grant,t.grant);
        const count=ctx.pages().length;
        send({op:"open",grant:ready.grant,seq:1,url:origin+"/second"});
        assert.ok((await t.next()).ok);
        assert.equal(ctx.pages().length,count+1);
        send({op:"read",grant:t.grant,seq:2});
      }
    }
    await t.ended();
    if(mode==="expire")await ctx.serviceWorkers().find(w=>w.url().endsWith("/worker.mjs")).evaluate(()=>{Date.now=realNow});
  }
  console.log("PASS timed approval, new tab and grant, member/site/access isolation, idle revoke, expiry");
}

async function runDownloads() {
 const login=await ctx.newPage();await login.goto(origin+"/login");await login.close();
 const control=ctx.pages()[0];await control.goto(base+"control.html");
 let turn=await connect(control,false);
 assert.equal((await turn.call("open",{url:origin+"/download"})).ok,true);
 let read=await turn.call("read");assert.equal(read.controls.length,4);
 assert.equal((await turn.call("download",{ref:read.controls.find(c=>c.label==="download file").ref})).error,"read_only");
 await control.locator("#stop").click();await turn.ended();
 turn=await connect(control,false,true);
 assert.equal((await turn.call("open",{url:origin+"/download"})).ok,true);
 read=await turn.call("read");
 const ref=read.controls.find(c=>c.label==="download file").ref;
 const result=await turn.call("download",{ref});assert.equal(result.ok,true);
 createdDownloads.push(result.download.path);
 assert.equal(result.download.bytes,23);
 assert.equal(await readFile(result.download.path,"utf8"),"TEAMX_VERIFIED_DOWNLOAD");
 assert.equal((await turn.call("download",{ref})).error,"observe_again");
 await control.locator("#stop").click();await turn.ended();
 for (const label of ["oversized","redirect"]) {
  turn=await connect(control,false,true);await turn.call("open",{url:origin+"/download"});
  read=await turn.call("read");
  turn.socket.write(JSON.stringify({grant:turn.grant,seq:3,op:"download",ref:read.controls.find(c=>c.label===label).ref})+"\n");
  await turn.ended();
 }
 turn=await connect(control,false,true);await turn.call("open",{url:origin+"/download"});read=await turn.call("read");
 const requested=new Promise(resolve=>{slowRequested=resolve;});
 const count=await control.evaluate(async()=> (await chrome.downloads.search({})).length);
 turn.socket.write(JSON.stringify({grant:turn.grant,seq:3,op:"download",ref:read.controls.find(c=>c.label==="slow download").ref})+"\n");
 await requested;await control.locator("#stop").click();await turn.ended();await delay(1800);
 assert.equal(await control.evaluate(async()=> (await chrome.downloads.search({})).length),count);
 console.log("PASS stop during download fetch prevented late file creation");
 console.log("PASS completed download matches actual file, separate grant, single-use ref, rejected cross-site/path/executable/oversize/redirect");
}

// Use the actual toolbar popup. A tab displaying control.html cannot
// reproduce the separate popup and parent window focus states on macOS.
async function runPopup() {
  assert.ok(!headless, "Run --popup with a visible Chrome window");
  const worker = ctx.serviceWorkers().find(w => w.url() === base + "worker.mjs");
  await worker.evaluate(() => chrome.action.openPopup());
  const cdp = await ctx.browser().newBrowserCDPSession();
  const target = (await cdp.send("Target.getTargets")).targetInfos.find(t => t.url === base + "control.html");
  assert.ok(target, "toolbar popup missing");
  const {sessionId} = await cdp.send("Target.attachToTarget", {targetId:target.targetId});
  let id = 0;
  async function popup(expression) {
    const command = {id:++id, method:"Runtime.evaluate", params:{expression, returnByValue:true, awaitPromise:true, userGesture:true}};
    const response = Promise.withResolvers();
    const listener = e => {
      if (e.sessionId !== sessionId) return;
      const message = JSON.parse(e.message);
      if (message.id === command.id) response.resolve(message);
    };
    cdp.on("Target.receivedMessageFromTarget", listener);
    try {
      await cdp.send("Target.sendMessageToTarget", {sessionId, message:JSON.stringify(command)});
      const reply = await Promise.race([response.promise, delay(5000,null,{ref:false})]);
      assert.ok(reply?.result && !reply.result.exceptionDetails, JSON.stringify(reply));
      return reply.result.result.value;
    } finally {
      cdp.off("Target.receivedMessageFromTarget", listener);
    }
  }
  const pending = new Promise(resolve => service.once("connection", resolve));
  await popup('document.querySelector("#connect").click()');
  const socket = await Promise.race([pending, delay(4000,null,{ref:false})]);
  assert.ok(socket, "no native popup connection");
  try {
    const stream = createInterface({input:socket})[Symbol.asyncIterator]();
    socket.write(JSON.stringify({request:"fixture", site:origin, access:"write"})+"\n");
    for (let i=0; i<50 && !await popup('document.querySelector("#site").value'); i++) await delay(50);
    assert.equal(await popup('document.querySelector("#site").value'), origin);
    const win = await popup("chrome.windows.getCurrent()");
    assert.equal(await popup("document.hasFocus()"), true);
    await popup('document.querySelector("#write").click(); document.querySelector("#approve").click()');
    const ready = JSON.parse((await receive(stream)).value);
    assert.equal(ready.event, "ready");
    assert.equal(ready.site, origin);
    assert.equal(ready.write, true);
    socket.write(JSON.stringify({grant:ready.grant,seq:1,op:"open",url:origin+"/"})+"\n");
    assert.equal(JSON.parse((await receive(stream)).value).ok, true);
    const work = await worker.evaluate(async () => (await chrome.tabs.query({})).find(t => t.url?.startsWith("http://127.0.0.1:")));
    assert.equal(work.windowId, win.id);
    assert.equal(work.active, false);
    console.log("PASS toolbar approval and background tab in original window", {parentFocused:win.focused});
  } finally {
    socket.destroy();
  }
}

async function runBaidu() {
  origin = "https://www.baidu.com";
  if (baiduFixture) {
    console.log("Offline Baidu fixture, no live search");
    await ctx.route(origin + "/**", route => {
      const path = new URL(route.request().url()).pathname;
      return route.fulfill({contentType:"text/html; charset=utf-8", body:path === "/"
        ? `<textarea id="chat-textarea" autocomplete="off"></textarea>
           <button id="chat-submit-button">百度一下</button>
           <form hidden action="/s"><input name="wd"><input type="submit"></form>`
        : '<div id="content_left"><h3>Go fixture result</h3></div>'});
    });
  }
  const control = ctx.pages()[0];
  await control.goto(base + "control.html");
  const turn = await connect(control, true);
  const query = "Go 语言";
  assert.ok((await turn.call("open", {url:origin+"/"})).ok);
  const page = ctx.pages().find(p => p.url() === origin + "/");
  assert.ok(page);
  page.on("framenavigated", frame => {
    if (frame === page.mainFrame()) console.log("Navigation", new URL(frame.url()).origin);
  });
  const first = await turn.call("read");
  const input = first.controls.find(c => c.action === "input" && /百度搜索|wd/.test(c.label));
  assert.ok(input, JSON.stringify(first.controls));
  console.log("PASS Baidu search input", input.label);
  await delay(1200);
  assert.deepEqual(await turn.call("input", {ref:input.ref, text:query}), {ok:true});
  const search = await turn.call("read");
  const submit = search.controls.find(c => c.action === "click" && c.label.trim() === "百度一下");
  assert.ok(submit, JSON.stringify(search.controls));
  console.log("PASS Baidu query entered and submit available");
  await delay(1200);
  const requested = page.waitForRequest(req => {
    const url = new URL(req.url());
    return req.isNavigationRequest() && url.origin === origin && url.pathname === "/s"
      && url.searchParams.get("wd") === query;
  }, {timeout:5000});
  const [, receipt] = await Promise.all([
    requested.then(() => console.log("PASS Baidu search navigation requested")),
    turn.call("click", {ref:submit.ref}),
  ]);
  assert.deepEqual(receipt, {ok:true});
  const result = await turn.call("read");
  assert.equal(new URL(page.url()).searchParams.get("wd"), query);
  const headings = await page.locator("#content_left h3").allInnerTexts();
  assert.ok(result.lines.some(line => /Go/i.test(line) && headings.includes(line)));
  console.log("PASS Baidu search result matches independent Chrome observation");
  await control.locator("#stop").click();
  await turn.ended();
}

async function runHTTPS() {
  origin = "https://example.com";
  const control = ctx.pages()[0];
  await control.goto(base + "control.html");
  const pending = new Promise(resolve => service.once("connection", resolve));
  await control.locator("#connect").click();
  const socket = await pending;
  const stream = createInterface({input:socket})[Symbol.asyncIterator]();
  socket.write(JSON.stringify({request:"C9a-2 HTTPS 只读验收",site:origin})+"\n");
  await control.locator("#site").waitFor();
  assert.equal(await control.evaluate(() => chrome.permissions.contains({origins:["https://example.com/*"]})),false);
  await control.locator("#grant button").first().click();
  console.log("请在隔离 Chrome 窗口确认 example.com 只读站点权限，限本次临时配置。");
  const first = await Promise.race([stream.next(),delay(600000,undefined,{ref:false}).then(()=>{throw Error("permission approval timeout")})]);
  const ready = JSON.parse(first.value);
  assert.equal(ready.site,origin);
  assert.equal(ready.write,false);
  assert.equal(await control.evaluate(() => chrome.permissions.contains({origins:["https://example.com/*"]})),true);
  let seq=0;
  async function call(op,args={}){
    socket.write(JSON.stringify({grant:ready.grant,seq:++seq,op,...args})+"\n");
    const r=JSON.parse((await receive(stream)).value);
    assert.equal(r.seq,seq);return r;
  }
  assert.equal((await call("open",{url:origin+"/"})).ok,true);
  const read=await call("read");
  assert.equal(read.ok,true);
  const page = ctx.pages().find(p=>p.url() === origin+"/");
  assert.ok(page);
  const expected=await page.locator("p").allInnerTexts();
  assert.ok(read.lines.length>0);
  assert.ok(read.lines.some(line=>expected.some(text=>text.includes(line))));
  console.log("PASS external HTTPS document content matches independent page observation");
  assert.equal((await call("input",{ref:"unauthorized",text:"never"})).error,"read_only");
  await control.locator("#stop").click();
  assert.equal((await receive(stream)).done,true);
  console.log("PASS external HTTPS permission transitioned false to true, native open/read, read-only refusal and revoke");
}

async function run(pid) {
  let control = ctx.pages()[0];
  await control.goto(base + "control.html");
  assert.equal(await control.evaluate(() => chrome.runtime.getManifest().name), "TeamX");
  assert.equal(await control.title(), "TeamX");
  assert.equal(await control.locator("header strong").innerText(), "TeamX");
  await control.waitForFunction(async () => await chrome.action.getBadgeText({}) === "!", null, {timeout:5000});
  await control.locator("#status").getByText("有新请求").waitFor();
  assert.equal(await control.locator("#grant").isVisible(), false);
  await new Promise(resolve => service.close(resolve));
  await control.waitForFunction(async () => await chrome.action.getBadgeText({}) === "", null, {timeout:5000});
  await control.locator("#status").getByText("未授权").waitFor();
  await listen(service, join(root, "service.sock"));
  console.log("PASS badge appears before connect and clears on listener expiry");
  const ui = await ctx.newPage();
  await ui.goto(app);
  await ui.locator("#messages .mention").first().waitFor();
  const other = await ctx.newPage();
  await other.goto(origin + "/login");
  for (const page of [ui, other, control]) {
    await (await ctx.newCDPSession(page)).send("Emulation.setFocusEmulationEnabled", {enabled: false});
  }
  const tabs = () => control.evaluate(async () => (await chrome.tabs.query({currentWindow:true}))
    .map(({id, index, active, windowId}) => ({id, index, active, windowId})));
  const input = ui.locator("#message-input");
  const route = ui.url();
  let draft = "未发送草稿";
  await ui.bringToFront();
  await input.fill(draft);
  const home = (await tabs()).find(t => t.active);
  async function focus() {
    await ui.bringToFront();
    await input.focus();
    await verify();
  }
  async function verify() {
    assert.equal(ui.url(), route);
    assert.equal(await input.inputValue(), draft);
    assert.equal((await tabs()).find(t => t.active).id, home.id);
    assert.deepEqual(await ui.evaluate(() => [document.hasFocus(), document.activeElement.id]), [true, "message-input"]);
    assert.equal(other.url(), origin + "/login");
    assert.equal(await other.locator("input").first().inputValue(), "");
    if (!headless && process.platform === "darwin") {
      const front = execFileSync("/usr/bin/osascript", ["-l", "JavaScript", "-e",
        'ObjC.import("AppKit"); $.NSWorkspace.sharedWorkspace.frontmostApplication.processIdentifier']);
      assert.equal(Number(front), pid, "test browser lost macOS foreground");
    }
  }
  async function start(write, path) {
    const peer = await connect(control, write);
    await focus();
    const before = await tabs();
    assert.deepEqual(await peer.call("open", {url: app}), {error: "denied"});
    const url = origin + path;
    assert.deepEqual(await peer.call("open", {url}), {ok: true});
    const after = await tabs();
    assert.equal(after.length, before.length + 1);
    const tab = after.at(-1);
    assert.equal(tab.windowId, home.windowId);
    assert.equal(tab.index, before.length);
    assert.equal(tab.active, false);
    const page = ctx.pages().find(page => page.url() === url);
    assert.ok(page);
    await (await ctx.newCDPSession(page)).send("Emulation.setFocusEmulationEnabled", {enabled: false});
    await verify();
    return {...peer, page, tab};
  }
  async function observe(peer, action) {
    const read = await peer.call("read");
    assert.ok(read.ok);
    assert.ok(read.lines.includes("session-ok"));
    assert.deepEqual(read.controls.map(c => [c.action, c.label]), [["input", "query"], ["click", "copy"]]);
    assert.doesNotMatch(JSON.stringify(read), /secret|loggedin|hidden/);
    return read.controls.find(c => c.action === action).ref;
  }
  const readOnly = await start(false, "/read");
  const ref = await observe(readOnly, "input");
  assert.deepEqual(await readOnly.call("input", {ref, text: "never"}), {error:"read_only"});
  assert.deepEqual(await readOnly.call("click", {ref:await observe(readOnly, "click")}), {error:"read_only"});
  assert.deepEqual(await readOnly.page.evaluate(() => window.log), []);
  await control.locator("#stop").click();
  await readOnly.ended();
  assert.equal(await readOnly.page.locator("input").first().inputValue(), "");
  console.log("PASS native connection, origin, read-only, login, revoke");
  const second = await control.evaluate(async url => {
    const win = await chrome.windows.create({url, focused:false});
    return {windowId:win.id, tabId:win.tabs[0].id};
  }, origin + "/unrelated");
  const peer = await start(true, "/work");
  const unrelated = ctx.pages().find(p => p.url() === origin + "/unrelated");
  assert.ok(unrelated);
  for (const target of [{tabId:home.id}, {tabId:second.tabId}, {windowId:second.windowId},
                         {selector:"input"}, {script:"alert(1)"}]) {
    assert.deepEqual(await peer.call("input", {ref:await observe(peer, "input"), text:"never", ...target}), {error:"denied"});
  }
  assert.equal(await peer.page.locator("input").first().inputValue(), "");
  assert.deepEqual(await peer.call("open", {url:app}), {error:"denied"});
  assert.deepEqual(await peer.call("open", {url:origin + "/search-form"}), {ok:true});
  const first = await peer.call("read");
  assert.deepEqual(first.controls.map(c=>c.action), ["input"]);
  await peer.page.evaluate(() => document.body.append("updated suggestions"));
  const query = "成都天气 & test";
  assert.ok((await peer.call("input", {ref:first.controls[0].ref,text:query})).ok);
  const changed = await peer.call("read");
  await peer.page.evaluate(() => document.forms[0].action = "/changed");
  assert.deepEqual(await peer.call("click", {ref:changed.controls[1].ref}), {error:"observe_again"});
  await peer.page.evaluate(() => document.forms[0].action = "/results");
  const search = await peer.call("read");
  assert.deepEqual(search.controls.map(c=>c.label), ["wd","搜索"]);
  await peer.page.evaluate(() => document.body.append("more suggestions"));
  assert.ok((await peer.call("click", {ref:search.controls[1].ref})).ok);
  assert.equal(peer.page.url(), origin+"/results?"+new URLSearchParams({wd:query}));
  assert.deepEqual((await peer.call("read")).lines, ["Search result"]);
  assert.deepEqual(await peer.call("click",{ref:search.controls[1].ref}),{error:"observe_again"});
  assert.ok((await peer.call("open",{url:origin+"/work"})).ok);
  console.log("PASS same-origin search, query only, stale refs and cross-origin refusal");
  const stale = await observe(peer, "input");
  await peer.page.evaluate(() => {
    const node = document.querySelector("input");
    node.replaceWith(node.cloneNode());
  });
  assert.deepEqual(await peer.call("input", {ref:stale, text:"never"}), {error:"observe_again"});
  const held = await observe(peer, "input");
  await control.locator("#pause").click();
  assert.deepEqual(await peer.next(), {event:"pause"});
  assert.deepEqual(await peer.call("input", {ref:held, text:"never"}), {error:"paused"});
  await control.locator("#resume").click();
  assert.deepEqual(await peer.next(), {event:"resume"});
  assert.deepEqual(await peer.call("input", {ref:held, text:"never"}), {error:"observe_again"});
  assert.equal(await peer.page.locator("input").first().inputValue(), "");
  console.log("PASS two windows, denied targets, DOM replacement, takeover and handback");

  await focus();
  await ui.evaluate(() => {
    window.focusLosses = 0;
    window.addEventListener("blur", () => window.focusLosses++);
  });
  const expected = [];
  for (let i=0; i<12; i++) {
    if (i % 3 === 0) {
      await peer.page.bringToFront();
      assert.equal((await tabs()).find(t => t.active).id, peer.tab.id);
      await focus();
    }
    if (i === 3 || i === 7) {
      await control.evaluate(([id,index]) => chrome.tabs.move(id, {index}), [peer.tab.id, i === 3 ? 0 : -1]);
      const order = await tabs();
      assert.equal(order.at(i === 3 ? 0 : -1).id, peer.tab.id);
    }
    const text = "agent-" + i;
    const ref = await observe(peer, "input");
    draft += "xy";
    await Promise.all([ui.keyboard.type("xy", {delay:25}), (async () => {
      assert.deepEqual(await peer.call("input", {ref, text}), {ok:true});
      assert.deepEqual(await peer.call("click", {ref:await observe(peer, "click")}), {ok:true});
    })()]);
    expected.push(text);
    assert.deepEqual(await peer.page.evaluate(() => window.log), expected);
    assert.equal(await peer.page.locator("output").textContent(), text);
    await verify();
  }
  assert.equal(await ui.evaluate(() => window.focusLosses), 4);
  assert.equal(await unrelated.locator("input").first().inputValue(), "");
  assert.equal(await readOnly.page.locator("input").first().inputValue(), "");
  console.log("PASS 12 concurrent edits and clicks, four returns, two moves, draft, route and focus");

  await observe(peer, "input");
  await peer.page.evaluate(() => history.pushState({}, "", "/spa"));
  await peer.ended();
  assert.equal(await peer.page.locator("input").first().inputValue(), "agent-11");
  for (const [name, change] of [
    ["reload", p => p.reload()],
    ["close", p => p.close()],
    ["detach", (_, id) => control.evaluate(([id, windowId]) => chrome.tabs.move(id, {windowId, index:-1}), [id, second.windowId])],
    ["popup", async p => {
      const popup = p.waitForEvent("popup");
      await p.evaluate(() => { window.open("/popup"); });
      const child = await popup;
      await child.close();
      await focus();
    }],
    ["redirect", p => p.goto(origin + "/redirect")],
  ]) {
    const turn = await start(true, "/" + name + "-before");
    await observe(turn, "input");
    await change(turn.page, turn.tab.id);
    await turn.ended();
    await verify();
    console.log("PASS invalidated", name);
  }
  const redirect = await connect(control, false);
  redirect.socket.write(JSON.stringify({grant:redirect.grant, seq:1, op:"open", url:origin + "/redirect"}) + "\n");
  await redirect.ended();
  const offline = await start(true, "/disconnect");
  const oldRef = await observe(offline, "input");
  offline.socket.destroy();
  await control.locator("#connect").waitFor();
  const manager = await ctx.newPage();
  await manager.goto("chrome://extensions/");
  const toggle = manager.locator("extensions-item#" + id + " #enableToggle");
  await toggle.waitFor();
  const beforeReload = await start(true, "/restart");
  assert.deepEqual(await beforeReload.call("input", {ref:oldRef, text:"never"}), {error:"observe_again"});
  await manager.bringToFront();
  await toggle.click();
  await beforeReload.ended();
  await checkPresence(false);
  await toggle.click();
  await checkPresence(true);
  control = manager;
  await control.goto(base + "control.html");
  await (await ctx.newCDPSession(control)).send("Emulation.setFocusEmulationEnabled", {enabled:false});
  await control.locator("#connect").waitFor();
  await control.locator("#status").getByText("有新请求").waitFor();
  const fresh = await start(true, "/fresh");
  assert.notEqual(fresh.grant, beforeReload.grant);
  fresh.socket.write(JSON.stringify({grant:beforeReload.grant, seq:3, op:"read"}) + "\n");
  await fresh.ended();
  for (const turn of [offline, beforeReload, fresh]) {
    assert.equal(await turn.page.locator("input").first().inputValue(), "");
  }
  await verify();
  console.log("PASS SPA, cross-origin landing, disconnect, extension disable/enable and old grant rejection");
}

try {
  const pid = await install();
  if (baidu) await runBaidu();
  else if (process.argv.includes("--popup")) await runPopup();
  else if(process.argv.includes("--timed")) await runTimed(); else if(downloads) await runDownloads(); else if(https) await runHTTPS(); else await run(pid);
  assert.deepEqual(errors, []);
} finally {
  await ctx?.close();
 for(const path of createdDownloads) await rm(path,{force:true});
  for (const srv of [service, server, site]) {
    srv.close();
    srv.closeAllConnections?.();
  }
  await rm(root, {recursive:true, force:true});
}
