export const scionMessages = {
  provider:"scion", avatarLabel:"SC",
  present(source, item, metadata) { return {title:`${metadata.label} · ${source.channel === "workitems" ? "工作项" : source.channel || "未知频道"}`}; },
};
