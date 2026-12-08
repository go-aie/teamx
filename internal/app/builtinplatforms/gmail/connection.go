package gmail

const connectHelp = `
Gmail personal Desktop OAuth:
  --application-id ID          Reuse the observed Google Desktop application
  --account-username EMAIL     Require this exact Google account
  --notifications true|false  Enable INBOX notifications (default true)
  --only-platform             Connect the account without enabling member features
Gmail personal connect enables the current member read-only tool and INBOX notifications;
--notifications=false keeps tools only and --only-platform keeps it account-only.
Existing switches and reauthorization retain saved intent. Linux multi-user authorization is unavailable.
Discover label IDs/names/types independently using platforms gmail-labels --platform-id ID --platform-version V [--query NAME].
Choose include/exclude labels in Settings > current member > Gmail > 邮件筛选; conversation choices use platforms skill --topic selection and the gmail_notification_labels card; confirm the linked member receipt before claiming settings saved.
This read-only directory command does not configure notification filters or Gmail mailbox rules.
Configure filters using complete member notifications config v2 (include_any/exclude_any); observe and preserve existing config and backfill_start.
Saving validates ID structure, not remote existence. Settings label controls are available; conversation choices use platforms skill --topic selection and the gmail_notification_labels card; confirm the linked member receipt before claiming settings saved.
`
