// Invoked by TestPlatformMessageSavedFactsAcrossHumanAndAgentViews. All message,
// preview and formal-read data comes from production Go producers and stores.
import assert from "node:assert/strict";
import {fixture} from "./web_member_platform_fixture.mjs";
import {launch,openMemberInbox} from "./web_app_harness.mjs";
import {markdownHTML} from "../assets/markdown.mjs";

// Decode across pipe chunks so long Chinese/emoji samples stay intact.
process.stdin.setEncoding("utf8");
let input="";for await(const chunk of process.stdin)input+=chunk;
const samples=JSON.parse(input);
assert.equal(samples.length,5,"all backend samples must reach the UI checks");
const part=(row,name)=>row.className===name ? row : row.children.map(child=>part(child,name)).find(Boolean);
const text=row=>[row.textContent,...row.children.map(text)].join(" ");
const reports=[];
for(const sample of samples){
  const {name,info,member,saved,chat,inbox,formal,directory,room_formal}=sample;
  const stream=directory.streams.find(s=>s.stream_ref===sample.stream_ref);
  assert.ok(stream,"the formally read stream must come from the actual directory");
  const agentContext=[stream.label,stream.source_label,formal.context].filter(Boolean).join(" ");
  assert.equal(chat.messages[1].text,saved.text);
  assert.equal(room_formal.entries[1].text,saved.text,"formal Room read preserves the actual saved envelope");
  assert.equal(room_formal.entries[1].seq,chat.messages[1].seq);
  assert.equal(room_formal.entries[1].external_source.provider,saved.source.provider);
  assert.deepEqual(chat.messages[1].source,saved.source);
  for(const field of ["sender","conversation","attachments","structured"]){
    assert.equal(field in chat.messages[1].source,false,`chat source must retain its real SourceRef schema: ${field}`);
  }
  const original=JSON.stringify(sample),api=fixture({empty:true});
  const selected={agent_id:member.agent_id,membership_id:member.membership_id,status:"paused",runner:{profile:"p"}};
  api.members.splice(0,api.members.length,selected);
  const room={room_id:info.room_id,room_instance:info.room_instance,name:"后端保存样本",status:"ready",service:info};
  api.hook=path=>{
    if(path==="/v1/rooms")return {service_epoch:api.epoch,operator:"tester",rooms:[room],teams:[]};
    if(path==="/v1/read")return structuredClone(chat);
    if(path==="/v1/member/inbox")return structuredClone(inbox);
    if(path==="/v1/member/inbox/status")return structuredClone(inbox.status);
  };
  const ui=await launch(api);
  const chatRow=ui.document.getElementById(`message-${chat.messages[1].seq}`);
  const chatBody=chatRow.querySelector(".message-text");
  await openMemberInbox(ui,member.membership_id);
  const inboxRow=ui.el("inbox-entries").children[0];
  const inboxBody=part(inboxRow,"message-text");
  const v=inbox.entries[0].item,f=formal.entries[0];
  assert.equal(chatBody.textContent,saved.text,"chat reads the saved envelope");
  assert.equal(inboxBody.textContent,v.text,"Inbox reads the production content projection");
  assert.equal(f.text,v.text,"formal input and human preview keep the same projected body");
  assert.equal(chatRow.querySelector(".author").textContent,part(inboxRow,"inbox-channel").textContent);
  assert.equal(f.author.id,v.sender.id.value);
  assert.equal(f.author.name,v.sender.name);
  const details=text(part(inboxRow,"inbox-source-details"));
  assert.ok(details.includes(v.sender.id.value),"sender ID stays inspectable");
  for(const key of ["reply_to","root_id","thread_id"]){
    if(v[key]?.value){assert.ok(details.includes(v[key].value),key);assert.equal(f[{reply_to:"reply_to",root_id:"root",thread_id:"thread"}[key]],v[key].value);}
  }
  assert.equal(!!f.truncated,!!v.truncated);
  assert.equal(!!f.metadata_truncated,!!v.metadata_truncated);
  if(v.truncated)assert.match(text(inboxRow),/正文已截断/);
  if(v.metadata_truncated)assert.match(text(inboxBody),/信息已截断/);
  const context=v.conversation || v.context;
  if(context?.name){
    const contextNode=part(inboxRow,"inbox-chat");
    if(name==="lark-legacy"){
      assert.equal(contextNode,undefined,"missing historical chat type must not be guessed into a group badge");
      assert.ok(details.includes(context.name),"saved historical context remains in source details");
    }else{
      assert.ok(contextNode,`${name}: source context must remain visible`);
      const fullContext=part(contextNode,"inbox-context-full");
      assert.equal(text(fullContext || contextNode).trim(),context.name);
      if(fullContext)assert.equal(contextNode.title,context.name,"full source context remains inspectable");
    }
    if(v.provider==="lark")assert.ok(agentContext.includes(context.name),"formal directory keeps the conversation context");
    else {assert.ok(agentContext.includes(v.project));assert.match(agentContext,/42/);}
  }

  // Apply the production Markdown renderer to the options installed by each
  // real application consumer. Stored envelopes and projected bodies differ.
  const chatHTML=markdownHTML(chatBody.textContent,chatBody.markdownOptions);
  const inboxHTML=markdownHTML(inboxBody.textContent,inboxBody.markdownOptions);
  assert.match(chatHTML,/NEEDLE_FACTS/);assert.match(inboxHTML,/NEEDLE_FACTS/);
  assert.doesNotMatch(chatHTML,/<script/);assert.doesNotMatch(inboxHTML,/<script/);
  // The source producer quotes GitLab Markdown. Use the actual rendered image
  // src to verify that both consumers retain their own locator and scope.
  for(const [html,seq,membership] of [[chatHTML,chat.messages[1].seq,false],[inboxHTML,inbox.entries[0].seq,true]]){
    if(html.includes("message-image")){
      const src=html.match(/<img[^>]+src="([^"]+)"/)[1].replaceAll("&amp;","&");
      const query=new URL(src,"http://fixture").searchParams;
      assert.equal(query.get("seq"),String(seq));assert.equal(query.get("room_id"),info.room_id);
      assert.equal(query.get("membership_id"),membership ? member.membership_id : null);
      if(membership)assert.equal(query.get("partition"),inbox.entries[0].partition);
    }
  }
  if(name==="gitlab-comment" || name==="gitlab-truncated" || name==="lark-rich"){
    assert.match(chatHTML,/message-image/);assert.match(inboxHTML,/message-image/);
    assert.ok(formal.images.length>0,"formal read reports actual image coverage separately");
    assert.ok(formal.images.every(image=>image.status!=="supplied"),"display permission is not model image supply");
  }
  if(name==="lark-rich"){
    assert.match(chatHTML,/message-annotation/);assert.match(inboxHTML,/message-annotation/);
    assert.ok(f.mentions.some(at=>at.id==="ou_reader" && at.is_receiver));
    assert.ok(details.includes("img_facts") && details.includes("未读取"));
  }
  if(name==="lark-legacy"){
    assert.equal(v.structured,false);
    assert.equal(f.mentions,undefined);assert.equal(f.attachments,undefined);
    assert.match(details,/历史通知/);
  }
  assert.equal(api.calls.some(c=>/confirm|\/send|\/member\/run/.test(c.path)),false,"UI does not consume or execute");
  assert.equal(JSON.stringify(sample),original,"rendering cannot mutate backend results");
  reports.push({name,chatSeq:chat.messages[1].seq,inboxSeq:inbox.entries[0].seq,formalEntries:formal.entries.length,truncated:!!v.truncated,metadataTruncated:!!v.metadata_truncated});
}
console.log(JSON.stringify({passed:true,samples:reports}));
