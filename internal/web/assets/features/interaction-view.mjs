import {selectedLegacySelectionProvider} from "../platform-contributions.mjs";
// A small page projection; business fields and durable records stay unchanged.
export function interactionView(op) {
  if(op.operation_id?.startsWith("ask."))return {
    id:op.operation_id,operationType:"ask",provider:"",kind:op.result?"result":"question",agentID:op.agent_id,
    membershipID:op.membership_id,sourceSeq:op.source_seq,sourceAuthor:op.source_author,createdAt:op.created_at,data:op
  };
 if(['final_authorization','native_approval','operator_reconcile'].includes(op.kind)&&op.progress)return {id:op.operation_id,operationType:'collaboration',sourceAttached:true,companionSeq:op.companion_seq,provider:'',kind:op.kind,agentID:op.source_member?.agent_id,membershipID:op.source_member?.membership_id,sourceSeq:op.display_seq || op.source_seq,noticeSeq:op.notice_seq || op.source_seq,replyToSeq:op.reply_to_seq || op.source_seq,sourceAuthor:op.source_author,createdAt:op.created_at,message:'',data:op};
 if(op.selection && op.initial)return {id:op.operation_id,operationType:'collaboration',provider:'',kind:'startup',agentID:op.agent_id,membershipID:op.membership_id,sourceSeq:op.source_seq,sourceAuthor:op.source_author,createdAt:op.created_at,message:typeof op.message==="string"?op.message:"",data:op};
  if(op.task_set && op.operation_id?.startsWith("task-set."))return {
    id:op.operation_id,operationType:"task-set",provider:"",kind:"draft",agentID:op.agent_id,
    membershipID:op.membership_id,sourceSeq:op.source_seq,sourceAuthor:op.source_author,createdAt:op.created_at,data:op
  };
  const selection=!!op.input;
  const provider=selection ? op.input.provider || selectedLegacySelectionProvider : op.provider;
  const kind=selection ? op.input.kind : op.interaction?.kind;
  return {id:op.operation_id,operationType:selection ? "selection" : "connect",provider,kind,
    agentID:op.agent_id,membershipID:op.membership_id,sourceSeq:op.source_seq,
    sourceAuthor:op.source_author,createdAt:op.created_at,message:typeof op.message==="string" ? op.message : "",data:op};
}
