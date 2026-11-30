## GitLab actions


GitLab image examples (when declared by input_schema):
Use root actions execute --tool {{ENTRY}}; GitLab tools run {{ENTRY}} remains the native CLI proxy.
Ordinary MR comment:
teamx actions execute --tool {{ENTRY}} --request '{"target_ref":"ref_MR","turn_number":1,"id":"mr-images-1","operation":"object.comment","input":{"body":"问题截图与修复效果","images":[{"message_seq":120,"attachment_id":"img_0123456789abcdef0123456789abcdef"}]},"policy_token":"CURRENT_TOKEN","authority":{"type":"human_reply","room_seq":122,"reason":"用户明确要求向该 MR 发送说明与这张图"}}'
Exact discussion reply:
teamx actions execute --tool {{ENTRY}} --request '{"target_ref":"ref_EXACT_DISCUSSION","turn_number":1,"id":"thread-images-1","operation":"discussion.reply","input":{"images":[{"message_seq":121,"attachment_id":"img_fedcba9876543210fedcba9876543210"}]},"policy_token":"CURRENT_TOKEN","authority":{"type":"human_reply","room_seq":122,"reason":"用户明确要求把第二张图回复到该准确讨论"}}'
authority.room_seq is the sending instruction, not the image source. Reuse context:{object_ref,unit_ref,unit_version} for an existing matter without duplicate top-level matter fields. Resolve a full GitLab project issue/MR/work item/comment URL with actions resolve --tool {{ENTRY}} --request '{"locator":{"url":"https://gitlab.example/group/project/-/merge_requests/42"},"turn_number":1}' when no usable ref exists. Copy actual refs/current turn/token; do not construct native-ID locators. Submit the whole selection once, then report the receipt. On ambiguity clarify; on unknown read the original ID and never resend.

GitLab image comments/replies require authority:{type:human_reply,room_seq,reason}
and current policy_token, one attempt; rule/instruction/question authority is not
accepted with images. Images are available only when input_schema declares them.
