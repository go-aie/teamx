// Static message contribution; connection/member/polling editors use the
// selected Catalog's profile and notification settings contracts.
export const controlledMessages = {
  provider: "controlled",
  avatarLabel: "C",
  present(source, item) {
    return {title: "Controlled account updates · P6C_RESOURCE_MARKER", sender: item.sender?.name || source.reference?.recipient_id?.value || "Controlled account"};
  },
};
