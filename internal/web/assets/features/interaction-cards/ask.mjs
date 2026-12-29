// A settled operation has no editor, including when reopened from history.
export function createAskResult(document,op) {
  const element=document.createElement("div"),question=document.createElement("span"),answer=document.createElement("strong");
  element.className="ask-result";
  element.setAttribute("role","status");
  question.textContent=op.question;
  const {status,value}=op.result;
  let text;
  if(status==="cancelled")text="已取消";
  else if(status==="expired")text="已过期";
  else if(op.kind==="credential") {
    if(status==="configured")text="✓ 已保存";
  } else if(status==="answered") {
    if(op.kind==="confirm")text=value?"✓ 已确认":"已拒绝";
    else text="✓ 已选择"+(Array.isArray(value)?value:[value]).map(choice=>"「"+choice+"」").join("、");
  }
  element.dataset.status=text?status:"unknown";
  answer.textContent=text || "提交结果未确认";
  element.append(question,answer);
  return {element,update(){},dispose(){element.remove();}};
}

// The password control only exists for a backend-described credential.
// Keep its value out of interaction state, retries and conversation drafts.
export function createAskCard({env,scope,actions},op) {
  const {document,request}=env;
  const id=op.operation_id,secret=op.kind==="credential",multiple=op.kind==="multiple";
  function node(tag,cls,text) {
    const el=document.createElement(tag);
    if(cls)el.className=cls;
    if(text)el.textContent=text;
    return el;
  }
  const element=node("section","platform-connect-interaction ask-card");
  const title=node("h3","",secret?"配置 "+op.question:op.question);
  const hint=node("p","ask-hint",secret
    ?op.purpose+" TeamX 只把配置状态返回给 Agent。"
    :op.kind==="confirm"?"确认结果会发送给 Agent。"
    :(multiple?"可选多项。":"")+"选择结果会发送给 Agent。");
  const fields=node("div","platform-selection-fields"),buttons=node("div","platform-connect-actions");
  const feedback=node("p","interaction-feedback");
  feedback.setAttribute("role","alert");
  element.append(title,hint,fields,buttons,feedback);
  let input,submitted=false,disposed=false;
  const options=[];
  if(secret) {
    input=node("input","field-control");
    input.type="password";
    input.autocomplete="new-password";
    input.spellcheck=false;
    input.maxLength=4096;
    input.placeholder=op.question;
    input.setAttribute("aria-label",op.question);
    fields.append(input);
  } else if(op.options) {
    for(const option of op.options) {
      const label=node("label","workspace-check"),choice=node("input");
      choice.type=multiple?"checkbox":"radio";
      choice.name=id;
      choice.value=option;
      options.push(choice);
      label.append(choice,node("span","",option));
      fields.append(label);
    }
  }
  function button(label,cls,answer) {
    const btn=node("button",cls,label);
    btn.type="button";
    btn.addEventListener("click",()=>void submit(answer()));
    buttons.append(btn);
    return btn;
  }
  let send;
  if(op.kind==="confirm") {
    button("确认","primary",()=>({confirm:true}));
    button("否","text-button",()=>({confirm:false}));
  } else {
    send=button(secret?"保存并继续":"提交","primary",()=>secret?{secret:input.value.trim()}:
      {choices:options.filter(o=>o.checked).map(o=>o.value)});
  }
  button("取消","text-button",()=>({cancel:true}));
  const blocked=()=>disposed || submitted || scope.busy(id) || scope.observationFailed();
  function update() {
    const disabled=blocked();
    for(const control of [...fields.querySelectorAll("input"),...buttons.children])control.disabled=disabled;
    if(send && !disabled)send.disabled=secret
      ?!input.value.trim() || /\s/.test(input.value.trim()) || new TextEncoder().encode(input.value).length>4096
      :!options.some(o=>o.checked);
    feedback.textContent=scope.error(id) || "";
  }
  fields.addEventListener("input",update);
  async function submit(answer) {
    if(blocked())return;
    const generation=scope.generation();
    if(secret)input.value="";
    scope.begin(id);
    try {
      await request("/v1/ask/answer",{...actions.identity(op),...answer},undefined,12000);
      submitted=true;
    } catch {
      if(scope.current(generation))scope.setError(id,"未能确认提交结果，请刷新后检查请求是否仍有效。");
    } finally {
      if(scope.current(generation)) {
        scope.end(id);
        void actions.reconcile();
      }
    }
  }
  return {element,update,clearSensitive(){if(secret){input.value="";update();}},dispose(){disposed=true;if(input)input.value="";element.remove();}};
}
