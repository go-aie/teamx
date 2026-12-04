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
`
