## Feishu target locators

Use the exact bound {{ENTRY}}. Locators: `{self:true}`, `{query:{object_type:chat,text:NAME}}`,
returned `candidates[i].locator` unchanged, or `{target_ref:REF}`. Clarify duplicate
names; retain incompleteness. Candidates are unverified; resolve the selected
locator on the same entry with the CURRENT turn. Reuse an existing valid target_ref.

teamx actions resolve --tool {{ENTRY}} --request '{"locator":{"self":true},"turn_number":1}'
