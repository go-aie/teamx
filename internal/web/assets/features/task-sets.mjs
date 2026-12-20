import { randomUUID } from "../random-id.mjs";
import { markdownHTML, openImagePreview } from "../markdown.mjs";
import { dismissOnBackdrop } from "../dialogs.mjs";
import { sameService } from "../client.mjs";

const bytes = data => Uint8Array.from(atob(data), c=>c.charCodeAt(0));
function encode(data) {
  let text = "";
  for (let i=0; i<data.length; i+=32768) text += String.fromCharCode(...data.subarray(i,i+32768));
  return btoa(text);
}

// Task operations always use the source captured when the dialog opened.
// A versioned package never resolves links against a member's working tree.
export function createTaskSets({env,runtime,roomsUI}) {
  const {document,window,request} = env, {$,state} = runtime;
  const dialog=$("task-sets"), body=$("task-sets-body"), error=$("task-sets-error");
  let scope, pending, dirty=false, release=[];
  const current = s => s && scope===s && s.caller.id===state.operator && sameService(s,state.info);
  function reset() {
    for (const close of release) close();
    release=[]; body.replaceChildren(); body.scrollTop=0; error.textContent=""; dirty=false;
  }
  function close(force=false) {
    if (!force && dirty && !window.confirm("放弃未保存的任务修改？")) return;
    scope=null; pending=null; body.inert=false; body.removeAttribute("aria-busy"); reset(); dialog.close();
    runtime.navigationChanged();
  }
  $("task-sets-close").addEventListener("click",()=>close());
  dialog.addEventListener("cancel",e=>{e.preventDefault(); close();});
  dismissOnBackdrop(dialog,()=>close());
  function el(tag,text="",style="") {
    const n=document.createElement(tag); n.className=style; n.textContent=text; return n;
  }
  function bar(...buttons) {
    const row=el("div","","task-bar"); row.append(...buttons); return row;
  }
  async function run(fn) {
    if (pending || !current(scope)) return;
    const s=scope;
    error.textContent=""; pending=s; body.inert=true; body.setAttribute("aria-busy","true");
    try { await fn(); }
    catch(e) { if (current(s)) error.textContent=e.message || "读取失败，请重试。"; }
    finally { if (pending===s) {pending=null; body.inert=false; body.removeAttribute("aria-busy");} }
  }
  function button(label,fn,style="secondary-button") {
    const b=el("button",label,style); b.type="button"; b.addEventListener("click",()=>run(fn)); return b;
  }
  async function call(action,data={}) {
    const s=scope;
    if (!current(s)) throw Error("会话已变化，请重新打开任务集。");
    const value=await request("/v1/collaboration/tasksets",{...s,action,...data},undefined,55000);
    if (!current(s)) throw Error("会话已变化。");
    return value;
  }
  const read = v=>({task_set:v.task_set,version:v.version});
  const write = v=>({task_set:v.task_set,expected_revision:v.revision});
  const get = async v=>detail(await call("get",{task_set:v.task_set}));
  const update = async (v,action,data={})=>detail(await call(action,{...write(v),...data}));
  const caption = v=>`v${v.version} · 已完成 ${v.completed}/${v.count}`+(v.cancelled?` · 已取消 ${v.cancelled}`:"")+(v.reserved?" · 已冻结":"")+(v.archived?" · 已归档":"");
  function importButton(v) {
    const file=el("input"); file.type="file"; file.accept=".zip";
    const s=scope;
    file.addEventListener("change",()=>run(async()=>{
      const zip=file.files[0];
      if (!zip || !current(s)) return;
      if (zip.size>37*1024*1024) throw Error("ZIP 文件过大。");
      const data=encode(new Uint8Array(await zip.arrayBuffer()));
      if (!current(s)) return;
      if (v) {
        if (window.confirm(`用 ${zip.name} 整体替换 v${v.version} 的任务和附件？`)) await update(v,"update",{zip:data});
      } else await create({zip:data});
    }));
    return button(v?"上传新版本":"导入 ZIP",()=>file.click());
  }
  async function list() {
    const items=await call("list");
    reset();
    body.append(bar(button("新建任务集",newPlan,"primary"),importButton(),button("刷新",list,"text-button")));
    if (!items.length) body.append(el("p","本会话还没有任务集。可新建草稿，或导入根目录包含 README.md 和 tasks/ 的 ZIP。","quiet"));
    for (const v of items.sort((a,b)=>Number(a.archived)-Number(b.archived))) {
      const row=button(v.title,()=>get(v),"collaboration-task");
      row.append(el("span",caption(v),"quiet")); body.append(row);
    }
  }
  async function create(data,id=randomUUID()) {
    const s=scope;
    try { detail(await call("create",{operation_id:id,...data})); }
    catch(e) {
      if (!e.status && current(s)) {
        error.replaceChildren(el("span","保存结果待核对。"),button("用原请求重试",()=>create(data,id)));
        return;
      }
      throw e;
    }
  }
  function download(file,name) {
    const link=el("a"), url=URL.createObjectURL(new Blob([bytes(file.data)],{type:"application/octet-stream"}));
    link.href=url; link.download=name; link.click(); window.setTimeout(()=>URL.revokeObjectURL(url),30000);
  }
  function preview(v,path,text) {
    const content=el("div","","message-text files-markdown");
    content.innerHTML=markdownHTML(text,{workspaceDocument:{path}});
    for (const link of content.querySelectorAll("button.workspace-file-link")) {
      link.addEventListener("click",()=>run(()=>original(v,link.dataset.filePath)));
    }
    for (const link of content.querySelectorAll("button.workspace-image-load")) {
      let url;
      link.addEventListener("click",()=>run(async()=>{
        if (url) {release.push(openImagePreview(document,url,link.dataset.imageAlt));return;}
        const file=await call("image",{...read(v),path:link.dataset.filePath});
        url=URL.createObjectURL(new Blob([bytes(file.data)],{type:file.mime}));
        release.push(()=>URL.revokeObjectURL(url));
        const img=el("img","","message-image"); img.alt=link.dataset.imageAlt; img.src=url; link.replaceChildren(img);
      }));
    }
    return content;
  }
  async function original(v,path) {
    const file=await call("file",{...read(v),path});
    if (!path.endsWith(".md")) {download(file,path.split("/").pop());return;}
    const text=new TextDecoder().decode(bytes(file.data));
    reset();
    const source=el("pre",text,"files-text");
    const rendered=preview(v,path,text); rendered.hidden=true;
    const toggle=button("预览",()=>{
      rendered.hidden=!rendered.hidden; source.hidden=!rendered.hidden;
      toggle.textContent=source.hidden?"源码":"预览";
    });
    body.append(bar(button("返回详情",()=>get(v),"text-button"),toggle,button("下载",()=>download(file,path.split("/").pop()))),
      el("p",path+" · v"+v.version,"quiet"),source,rendered);
  }
  function documentView(v,t,path) {
    const section=el("div");
    for (const [title,text] of [["",t.body],["设计说明",t.design_doc],["验收标准",t.acceptance]]) {
      if (!text) continue;
      if (title) section.append(el("strong",title));
      section.append(preview(v,path,text));
    }
    return section;
  }
  function startup(v) {
    reset();
    const source=el("select","","field-control"),repo=el("input","","field-control"),target=el("input","","field-control");
    for(const message of [...state.messages.values()].sort((a,b)=>b.seq-a.seq)){
      if(message.author.kind!=="human"||message.author.id!==state.operator||message.event||message.directed)continue;
      const option=el("option",message.text.slice(0,120));option.value=message.seq;source.append(option);
    }
    repo.type="url";repo.placeholder="仓库 URL";target.placeholder="留空使用仓库默认分支";
    body.append(el("h3",v.title+" · v"+v.version));
    for(const [label,input] of [["原始请求",source],["代码仓库",repo],["目标分支",target]]){
      const row=el("label",label);row.append(input);body.append(row);
    }
    const id=randomUUID();
    body.append(bar(button("返回",()=>detail(v)),button("生成启动卡",async()=>{
      if(!source.value||!repo.value.trim())throw Error("请选择原会话中的请求并填写仓库地址。");
      const s=scope;
      await request("/v1/collaboration/startup",{...s,service_epoch:state.catalog.service_epoch,operation_id:id,input:{source_seq:Number(source.value),task_set:v.task_set,task_version:v.version,repository_url:repo.value.trim(),target_branch:target.value.trim()}},undefined,55000);
      if(current(s)){close(true);await runtime.refresh();}
    },"primary")));
  }
  function detail(v) {
    reset();
    const actions=bar(button("返回列表",list,"text-button"),button("刷新",()=>get(v),"text-button"));
    const copyID=randomUUID();
    actions.append(button("复制为草稿",async()=>detail(await call("copy",{...read(v),operation_id:copyID}))));
    if (!v.reserved && !v.archived && !v.completed && !v.cancelled) actions.append(button("编辑",()=>edit(v)),importButton(v));
    if (!v.reserved && !v.archived) actions.append(button("归档",()=>{if(window.confirm("归档后只能查看或复制。确定归档？"))return update(v,"archive");},"text-button"));
    if(v.collaboration_room)actions.append(button("进入协作",()=>{if(roomsUI.openRoomLink(v.collaboration_room))close(true);}));
    if(v.can_start_code)actions.append(button("准备代码协作",()=>startup(v),"primary"));
    body.append(actions,el("h3",v.title),el("p",caption(v)+(v.all_cancelled?" · 全部取消":v.all_completed?" · 待整体验收":""),"quiet"));
    const version=el("select","","field-control"); version.setAttribute("aria-label","定义版本");
    for(let i=v.version;i>0;i--){const option=el("option","v"+i);option.value=i;version.append(option);}
    const selected=()=>({task_set:v.task_set,version:Number(version.value)});
    body.append(bar(version,button("查看原文",()=>files(selected())),button("导出 ZIP",async()=>{
      const item=selected();download(await call("export",read(item)),`tasks-v${item.version}.zip`);
    })),documentView(v,v,"README.md"));
    for(const task of v.tasks) {
      const result=Object.hasOwn(v.results||{},task.id)?v.results[task.id]:null;
      const ready=v.ready?.includes(task.id);
      const status=result?.state==="completed"?"已完成":result?.state==="cancelled"?"已取消 · "+result.reason:ready?"可开始":v.blocked_by?.[task.id]?.length?"等待 "+v.blocked_by[task.id].join("、"):"执行中";
      const row=el("details"), summary=el("summary",task.title);
      summary.append(el("span",task.id+" · "+status,ready?"quiet task-ready":"quiet"));
      row.append(summary);
      row.addEventListener("toggle",()=>{
        if(!row.open||row.children.length>1)return;
        if(task.depends_on?.length)row.append(el("p","前置任务 · "+task.depends_on.join("、"),"quiet"));
        row.append(documentView(v,task,task.file));
        const commands=bar(button("原文",()=>original(v,task.file),"text-button"));
        if(!result&&!v.reserved&&!v.archived) {
          if(ready)commands.append(button("标记完成",()=>{if(window.confirm("确认完成后将锁定任务定义。继续？"))return update(v,"complete",{task:task.id});},"primary"));
          commands.append(button("取消任务",()=>{
            const reason=window.prompt("取消后依赖此项的任务会继续阻塞，任务定义将锁定。请输入原因。");
            if(reason!==null)return update(v,"cancel",{task:task.id,reason});
          },"text-button"));
        }
        row.append(commands);
      });
      body.append(row);
    }
  }
  async function files(v) {
    const entries=await call("files",read(v));
    reset(); body.append(bar(button("返回当前详情",()=>get(v),"text-button"),el("span","任务包 · v"+v.version)));
    for(const f of entries)body.append(button(f.name,()=>f.name.startsWith("assets/")?download(f,f.name.split("/").pop()):original(v,f.name),"collaboration-task"));
  }
  function editorHeader(title,back) {
    reset();
    body.append(bar(button("返回",()=>{if(!dirty||window.confirm("放弃修改？"))return back();},"text-button"),el("strong",title)));
  }
  function newPlan() {
    editorHeader("新建任务集",list);
    const operation=randomUUID(), fields=el("div","","task-form"), rows=new Map();
    function field(parent,label,tag="input") {
      const line=el("label",label), input=el(tag,"","field-control");
      line.append(input);parent.append(line);
      return input;
    }
    const title=field(fields,"任务集名称"), bodyText=field(fields,"目标与约束（可选）","textarea");
    fields.addEventListener("input",()=>{dirty=true;});
    let number=0;
    function add() {
      const key="task-"+(++number), row=el("section"), dependencies=el("div","","task-deps");
      const name=field(row,"任务 "+number), work=field(row,"工作内容","textarea");
      work.placeholder="支持 Markdown，可用 ## 验收标准 补充验收要求。";
      for(const [id,previous] of rows) {
        const label=el("label"), check=el("input"), text=el("span");
        check.type="checkbox"; check.value=id;
        const sync=()=>{text.textContent=previous.name.value||previous.label;};
        previous.name.addEventListener("input",sync); sync();
        label.append(check,text); dependencies.append(label);
      }
      if(rows.size)row.append(el("span","前置任务（可多选）","quiet"),dependencies);
      row.append(button("移除",()=>{
        rows.delete(key);row.remove();dirty=true;
        for(const other of rows.values())other.dependencies.querySelector('input[value="'+key+'"]')?.parentNode.remove();
      },"text-button"));
      fields.append(row); rows.set(key,{name,work,dependencies,label:"任务 "+number});
      return name;
    }
    add();
    body.append(fields,bar(button("添加任务",()=>{dirty=true;add().focus();}),button("保存草稿",async()=>{
      const tasks=Array.from(rows,([key,r])=>({key,title:r.name.value,body:r.work.value,
        depends_on:Array.from(r.dependencies.querySelectorAll("input:checked"),c=>c.value)}));
      if(!title.value.trim()||!tasks.length||tasks.some(t=>!t.title.trim()||!t.body.trim()))
        throw Error("请填写任务集名称，并为每项任务填写名称和工作内容。");
      await create({task_plan:{title:title.value,body:bodyText.value,tasks}},operation);
    },"primary")));
  }
  async function edit(v) {
    const entries=await call("files",read(v));
    editorHeader("编辑 v"+v.version,()=>detail(v));
    body.append(el("p","用 Markdown 编写。任务 id 在本集合内唯一，depends_on 填前置任务的 id。","quiet"));
    const fields=el("div"), editors=new Map();
    let number=0;
    function add(file) {
      const block=el("div"), editor=el("textarea","","field-control");
      editor.setAttribute("aria-label",file.name); editor.spellcheck=false;
      editor.value=file.text??new TextDecoder().decode(bytes(file.data));
      const initial=editor.value;
      editors.set(file.name,()=>({name:file.name,data:file.data&&initial===editor.value?file.data:encode(new TextEncoder().encode(editor.value))}));
      const heading=bar(el("strong",file.name));
      if(file.name!=="README.md")heading.append(button("移除",()=>{block.remove();editors.delete(file.name);dirty=true;},"text-button"));
      editor.addEventListener("input",()=>{dirty=true;});
      block.append(heading,editor); fields.append(block);
      return editor;
    }
    function appendTask(){
      do{number++;}while(editors.has(`tasks/new-${number}.md`));
      return add({name:`tasks/new-${number}.md`,text:`---\nid: task-${number}\ntitle: \ndepends_on: []\n---\n\n`});
    }
    const assets=entries.filter(f=>f.name.startsWith("assets/"));
    for(const f of entries)if(!f.name.startsWith("assets/"))add(f);
    body.append(fields,bar(button("添加任务",()=>{dirty=true;appendTask().focus();}),button("保存草稿",async()=>{
      const files=[...assets,...Array.from(editors.values(),read=>read())];
      await update(v,"update",{files});
    },"primary")));
  }
  return {
    get active(){return dialog.open;},
    syncIdentity(){if(scope&&!current(scope))close(true);},
    open(){
      scope={...state.info,caller:{kind:"human",id:state.operator}};
      dialog.showModal();runtime.navigationChanged();return run(list);
    }
  };
}
