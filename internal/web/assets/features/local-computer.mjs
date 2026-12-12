const reasons = {
  disabled:"访问已关闭。启用后请在私聊成员档案中选择这台 Mac。",
  invalid:"授权记录异常，已暂停访问。请检查这台 Mac 的 TeamX 配置。",
  locked:"请在目标 Mac 登录并解锁桌面，确认 TeamX 控件可用后重新发起。",
  busy:"桌面正被占用。请稍后重新发起，本次不会排队。",
  confirming:"等待在 Mac 上确认。拒绝或超时后本回合不再申请。",
  confirm_or_running:"正在操作。请勿同时使用键鼠。",
  declined:"上次请求已拒绝或超时。需要时请重新发起。",
  turn_closed:"本回合已停止，请核对操作结果。",
  accessibility:"请为 DSH Computer Use.app 开启辅助功能后重新发起。",
  screen_recording:"请为 DSH Computer Use.app 开启屏幕录制后重新发起。",
  device_unavailable:"请核对 Mac 安装包、应用签名和系统权限后重新发起。",
  stopped:"已停止接收新请求。请核对旧程序已退出、键鼠已释放及实际结果，再恢复。",
  recovery_required:"上次结果未知。请检查旧程序和键鼠状态，核对实际结果后在设置中恢复。请勿重复操作。"
};
export function macStatus(local) {
  if (!local) return "这台 Mac 暂不可用，可关闭或切换电脑。";
  const reason = local.outcome_unknown ? "recovery_required" : local.reason;
  return local.name + " · " + (reasons[reason] || (local.available ? "可申请使用，每回合需在 Mac 上确认。" : "暂不可用"));
}

export function changeMac(request, operator, data, action) {
  return request("/v1/computer/local", {
    caller:{kind:"human", id:operator}, service_epoch:data.service_epoch,
    installation_id:data.installation_id, expected_version:data.local.version, action,
    ...(data.room_id ? {room_id:data.room_id,room_instance:data.room_instance} : {})
  });
}
