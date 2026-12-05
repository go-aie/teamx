// Platform-owned markup; the shared shell only provides mount slots.
export const larkConnectionHTML = `<div id="connection-profile-row" class="connection-field connection-field-wide" hidden>
          <div id="connection-application" class="connection-identity-row" hidden>
            <div class="connection-identity-copy"><p class="connection-section-label">应用</p><p id="connection-application-name" class="connection-identity-value"></p></div>
            <button id="connection-application-change" class="text-button" type="button" aria-controls="connection-application-picker" aria-expanded="false">更换…</button>
          </div>
          <section id="connection-application-picker" class="connection-inline-panel" aria-label="更换应用" hidden>
            <div id="connection-profile-choice" hidden><label for="connection-profile">选择本机应用</label><select id="connection-profile" aria-describedby="platforms-feedback" class="field-control"></select></div>
            <div class="connection-account-actions"><button id="connection-setup-other" class="secondary-button" type="button">连接其他应用</button><button id="connection-application-dismiss" class="text-button" type="button">收起</button></div>
          </section>
          <div id="connection-account-section" class="connection-identity-row">
            <div class="connection-identity-copy"><p class="connection-section-label">账号</p><div class="connection-account-line"><p id="connection-account" class="connection-account" role="status" aria-live="polite">正在检测账号…</p><span id="connection-account-state" class="connection-account-state" hidden></span></div></div>
            <details id="connection-account-manage" class="connection-manage" hidden>
              <summary>管理…</summary>
              <div class="connection-manage-actions menu-surface">
                <button id="connection-reauthorize" class="text-button" type="button">重新授权</button>
                <button id="connection-account-reverify" class="text-button" type="button">重新核验</button>
                <button id="connection-logout" class="text-button danger-text" type="button" hidden>退出登录</button>
              </div>
            </details>
          </div>
          <section id="connection-guided" class="connection-guided" aria-label="应用配置" hidden>
            <p id="connection-guided-hint" class="quiet"></p>
            <button id="connection-setup-start" class="secondary-button" type="button">配置并连接</button>
          </section>
          <div class="connection-account-actions">
            <button id="connection-login" class="secondary-button" type="button" hidden>登录飞书</button>
            <button id="connection-login-cancel" class="text-button" type="button" hidden>取消本次登录</button>
            <button id="connection-recheck" class="secondary-button" type="button" hidden>重新检测</button>
          </div>
          <div id="connection-login-panel" class="connection-login-panel" hidden>
            <p id="connection-login-hint" class="quiet">打开链接或扫码完成授权，页面会自动更新。</p>
            <a id="connection-login-link" target="_blank" rel="noopener noreferrer">打开授权页面 ↗</a>
            <img id="connection-login-qr" width="192" height="192" alt="飞书 / Lark 登录授权二维码">
          </div>
          <details id="connection-advanced" class="connection-advanced">
            <summary>修复连接</summary>
            <p class="quiet">先检查本机工具与应用配置，修复后重新检测。</p>
            <details id="connection-setup" class="connection-setup" hidden>
              <summary>通过 CLI 配置应用</summary>
              <fieldset class="connection-setup-choice">
                <legend class="sr-only">选择应用配置方式</legend>
                <label><input id="connection-setup-new" type="radio" name="connection-setup-mode" value="new" checked>创建新应用</label>
                <label><input id="connection-setup-existing" type="radio" name="connection-setup-mode" value="existing">使用已有应用</label>
              </fieldset>
              <p id="connection-setup-hint"></p>
              <p class="quiet">请在运行 TeamX 的机器上，使用启动 TeamX 的同一系统用户执行。</p>
              <div class="connection-setup-command"><code id="connection-setup-command"></code><button id="connection-setup-copy" class="secondary-button" type="button">复制命令</button></div>
              <p id="connection-setup-copy-status" class="quiet" role="status" aria-live="polite"></p>
              <p class="quiet">完成配置后，点击「重新检测」继续。</p>
            </details>
            <label id="connection-executable-label" for="connection-executable">CLI 可执行文件路径</label><input id="connection-executable" placeholder="自动检测 lark-cli，可填写绝对路径" aria-describedby="connection-cli-hint platforms-feedback" spellcheck="false" class="field-control">
            <p id="connection-cli-hint" class="quiet">使用 TeamX 服务所在机器及运行用户的 lark-cli 1.0.99。登录凭据由 CLI 管理。</p>
            <button id="connection-detect" class="secondary-button" type="button">重新检测</button>
          </details>
          <section id="connection-capabilities" class="connection-capabilities" aria-label="账号权限" hidden>
            <div class="connection-capability-heading">
              <p id="connection-capability-status" role="status" aria-live="polite"></p>
              <button id="connection-capability-check" class="text-button button-compact" type="button" hidden>重新检查</button>
            </div>
            <div class="connection-capability-actions">
              <a id="connection-application-permissions" target="_blank" rel="noopener noreferrer" hidden>请管理员补充权限 ↗</a>
              <button id="connection-authorize" class="secondary-button button-compact" type="button" hidden>补全授权</button>
            </div>
            <details id="connection-capability-details" class="connection-capability-details">
              <summary>权限明细</summary>
              <ul id="connection-capability-list" aria-label="账号权限明细"></ul>
              <p class="quiet">使用工具需在成员中启用；本人投递另需身份核验。</p>
            </details>
          </section>
        </div>`;

export const larkNotificationsHTML = `<div id="notification-panel-messages" aria-label="飞书通知设置" hidden>
            <section class="workspace-form notification-settings lark-settings" aria-label="飞书通知设置">
              <fieldset id="lark-fields">
                <div class="notification-settings-row">
                  <div hidden><label for="lark-connection">平台</label><select id="lark-connection" aria-describedby="lark-account" class="field-control"></select><p id="lark-account" class="quiet" role="status"></p></div>
                  <div hidden><select id="lark-target" disabled aria-label="固定接收者" class="field-control"></select></div>
                </div>
                <section id="lark-settings" class="notification-scope" aria-label="接收范围">
                  <input id="lark-enabled" type="checkbox" hidden><span id="lark-state" class="sr-only" role="status"></span>
                  <details id="lark-private-settings" class="notification-channel">
                    <summary class="notification-settings-heading"><label class="workspace-check"><input id="lark-private-enabled" type="checkbox" aria-label="启用人员私聊"></label><span class="notification-channel-disclosure"><span id="lark-private-title" class="notification-channel-title">人员私聊</span></span></summary>
                    <div class="notification-channel-body" aria-labelledby="lark-private-title">
                      <label id="lark-scope-option" class="workspace-check"><input id="lark-scope" type="checkbox" aria-describedby="lark-scope-help">全部人员</label>
                      <p id="lark-scope-help" class="quiet" hidden>自动接收后续新增的人员私聊。</p>
                      <div id="lark-private-chat-selection">
                        <details id="lark-private-chat-picker" class="lark-chat-picker choice-picker">
                          <summary id="lark-private-chat-picker-summary" aria-describedby="lark-private-chat-picker-hint">选择人员</summary>
                          <div id="lark-private-chat-selected" class="lark-chat-selected" aria-label="已选人员"></div>
                          <div class="lark-chat-controls">
                            <label for="lark-private-chat-search" class="sr-only">搜索人员名称</label><input id="lark-private-chat-search" type="search" placeholder="搜索联系人姓名" autocomplete="off" class="field-control">
                          </div>
                          <p id="lark-private-chat-picker-status" class="quiet" role="status" aria-live="polite"></p>
                          <div id="lark-private-chat-options" class="lark-chat-options" aria-label="可选人员"></div>
                          <div class="lark-chat-actions"><button id="lark-private-chat-more" type="button" class="text-button" hidden>加载更多</button><button id="lark-private-chat-refresh" type="button" class="text-button">刷新列表</button></div>
                        </details>
                        <p id="lark-private-chat-selection-error" class="form-error" role="alert" hidden></p>
                      </div>
                      <p id="lark-private-chat-picker-hint" class="quiet" role="status" hidden></p>
                    </div>
                  </details>
                  <details id="lark-groups-settings" class="notification-channel">
                    <summary class="notification-settings-heading"><label class="workspace-check"><input id="lark-groups-enabled" type="checkbox" aria-label="启用群聊"></label><span class="notification-channel-disclosure"><span id="lark-groups-title" class="notification-channel-title">群聊</span></span></summary>
                    <div class="notification-channel-body" aria-labelledby="lark-groups-title">
                      <label id="lark-groups-scope-option" class="workspace-check"><input id="lark-groups-scope" type="checkbox">全部群聊</label>
                      <div id="lark-groups-chat-selection">
                        <details id="lark-groups-chat-picker" class="lark-chat-picker choice-picker">
                          <summary id="lark-groups-chat-picker-summary" aria-describedby="lark-groups-chat-picker-hint">选择群聊</summary>
                          <div id="lark-groups-chat-selected" class="lark-chat-selected" aria-label="已选群聊"></div>
                          <div class="lark-chat-controls">
                            <label for="lark-groups-chat-search" class="sr-only">搜索群聊名称</label><input id="lark-groups-chat-search" type="search" placeholder="搜索群名" autocomplete="off" class="field-control">
                          </div>
                          <p id="lark-groups-chat-picker-status" class="quiet" role="status" aria-live="polite"></p>
                          <div id="lark-groups-chat-options" class="lark-chat-options" aria-label="可选群聊"></div>
                          <div class="lark-chat-actions"><button id="lark-groups-chat-more" type="button" class="text-button" hidden>加载更多</button><button id="lark-groups-chat-refresh" type="button" class="text-button">刷新列表</button></div>
                        </details>
                        <p id="lark-groups-chat-selection-error" class="form-error" role="alert" hidden></p>
                      </div>
                      <p id="lark-groups-chat-picker-hint" class="quiet" role="status" hidden></p>
                      <div id="lark-group-settings" class="notification-filter-row">
                        <label for="lark-group-mode">群聊消息</label>
                        <div class="lark-group-controls">
                          <select id="lark-group-mode" aria-describedby="lark-group-mode-help" class="field-control"><option value="mentions">按 @</option><option id="lark-group-mode-all" value="all">全部消息</option></select>
                          <div id="lark-group-mentions" class="lark-group-mentions">
                            <label class="workspace-check"><input id="lark-group" type="checkbox" checked>@我</label>
                            <label class="workspace-check"><input id="lark-all" type="checkbox">@所有人</label>
                          </div>
                        </div>
                      </div>
                      <p id="lark-group-cost-warning" class="notification-cost-warning" role="status" hidden>全部群消息可能显著增加模型用量和费用，建议选择指定群，或仅接收「@我／@所有人」。</p>
                      <details class="notification-help"><summary>接收说明</summary><p id="lark-group-mode-help" class="quiet">筛选用于他人消息；本人消息和回复作为上下文接收。两个 @ 选项均关闭时，仅接收本人上下文。“我”指当前平台账号。</p></details>
                    </div>
                  </details>
                  <div id="lark-attention-slot"></div>
                  <details id="lark-advanced-settings" class="notification-advanced"><summary>高级设置</summary>
                  <div class="notification-settings-row">
                    <div><label for="lark-backfill">开始接收时间</label><select id="lark-backfill" aria-describedby="lark-backfill-help" class="field-control"><option value="0">从开启时刻</option><option value="3600">最近 1 小时</option><option value="86400">最近 24 小时</option><option value="custom">指定时间</option></select><div id="lark-backfill-locked" class="notification-backfill-locked" aria-describedby="lark-backfill-help" hidden><span id="lark-backfill-value"></span><small>已锁定</small></div></div>
                    <div><label for="lark-interval">检查间隔（秒）</label><input id="lark-interval" type="number" min="3" max="3600" value="10" title="3～3600 秒" class="field-control"></div>
                  </div>
                  <div id="lark-backfill-custom" hidden><label id="lark-backfill-start-label" for="lark-backfill-start">起始时间</label><span class="date-time-field"><input id="lark-backfill-start" type="text" aria-describedby="lark-backfill-help lark-backfill-error" class="field-control" autocomplete="off" spellcheck="false" placeholder="YYYY-MM-DD HH:mm:ss"><button id="lark-backfill-start-toggle" class="date-time-toggle" type="button" aria-label="选择飞书接收起始时间"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="15" rx="2"/><path d="M8 3v4m8-4v4M4 10h16"/></svg></button></span></div>
                  <p id="lark-backfill-help" class="quiet">首次开启后固定接收起点。</p>
                  <p id="lark-backfill-error" class="form-error" role="alert" hidden></p>
                  </details>
                </section>
              </fieldset>
              <div class="gitlab-events-actions notification-settings-actions form-actions"><button id="lark-save" class="primary" type="button">保存设置</button><p id="lark-feedback" class="quiet" role="status" aria-live="polite"></p></div>
              <p id="lark-error" class="form-error" role="alert" hidden></p>
              <details id="lark-sync-status" class="gitlab-events-records"><summary>同步与诊断</summary><button id="lark-sync" class="text-button" type="button">立即同步</button><p id="lark-diagnostics" class="quiet"></p><ul id="lark-branch-status" hidden></ul><ul id="lark-chat-status" hidden></ul><button id="lark-manage-platforms" class="text-button" type="button">管理平台 ↗</button></details>
            </section>
          </div>`;
