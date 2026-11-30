## GitLab target locators

Use the exact bound {{ENTRY}}. `locator:{url:FULL_HTTPS_PROJECT_ISSUE_MR_OR_WORK_ITEM_URL}`
accepts optional #note_ID, #discussion_FULL_ID or /notes/ID; `{target_ref:REF}` reuses
an existing target. URL resolution needs no notification, matter or Workspace.
A project issue/MR/work item URL selects object.comment; a comment or reply URL
retains its note and selects discussion.reply in its verified thread. Ordinary
comments can become threads; system notes cannot be replied to. Unsupported/missing
anchors never fall back to an object comment; clarify an unspecified thread first.

teamx actions resolve --tool {{ENTRY}} --request '{"locator":{"url":"https://gitlab.example/group/project/-/merge_requests/42#note_99"},"turn_number":1}'
