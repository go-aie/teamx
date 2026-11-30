## Feishu action inputs and authority

Self message.send_self omits policy_token/authority. Group message.send requires
current policy_token and authority:{type:human_reply,room_seq:ACTUAL_HUMAN_SEQ,reason:INTERPRETATION}.
Group sends require the direct Room instruction; self evidence grants no group
permission. Message replies remain text only. Self/group image sends need a
resolved input_schema declaring images. Do not let optional image.upload readiness
block text actions. Send the complete text/image selection as one action.

teamx actions execute --tool {{ENTRY}} --request '{"target_ref":"ref_...","turn_number":1,"id":"save-1","operation":"message.send_self","input":{"body":"保存这段文字"}}'
