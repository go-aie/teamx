export function scionWorkspaceHelp(members) {
  return `${members===1 ? "为助理准备工作副本" : "为房间内所有 Agent 准备独立工作副本"}；目录切换会更新相关助理的上下文。`;
}

export function scionWorkspaceStatus(link) {
  if(!link)return "";
  return ({waiting_notification:"工作仓库：等待通知配置完成。",pending:"通知已保存；工作仓库等待当前执行结束后初始化。",running:"通知已保存；工作仓库正在初始化…",completed:"已设为工作仓库。",failed:link.error_code==="conflict" ? "工作区或连接已变化，请到工作目录中核对仓库设置。" : "工作仓库初始化未完成，通知配置保留。"})[link.status] || "工作仓库状态待核对。";
}

export const canRetryScionWorkspace=link=>link?.status==="failed" && link.error_code!=="conflict";
