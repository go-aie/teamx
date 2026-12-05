// GitLab owns these forms; slots preserve the existing page order.
export const gitlabConnectionHTML = {
  "gitlab-service-application-row": `<div id="gitlab-service-application-row" class="connection-field connection-field-wide" hidden><label for="gitlab-service-application">GitLab 平台</label><select id="gitlab-service-application" class="field-control"></select></div>`,
  "gitlab-reuse": `<section id="gitlab-reuse" class="connection-field-wide connection-inline-panel" aria-label="GitLab 应用复用" hidden>
          <p id="gitlab-reuse-summary" role="status" aria-live="polite"></p>
          <button id="gitlab-repair-application" class="primary" type="button" hidden>修改应用配置</button>
          <div id="gitlab-application-choice" hidden><label for="gitlab-application">选择兼容应用</label><select id="gitlab-application" class="field-control"></select></div>
          <details id="gitlab-compatibility-details" hidden>
            <summary>查看详情</summary>
            <ul id="gitlab-application-issues"></ul>
          </details>
        </section>`,
  "gitlab-account-row": `<div id="gitlab-account-row" class="connection-field connection-field-wide">
          <div class="connection-identity-row">
            <div class="connection-identity-copy"><p class="connection-section-label">账号</p><p id="gitlab-account" class="connection-account" role="status" aria-live="polite">未连接</p></div>
            <details id="gitlab-account-manage" class="connection-manage" hidden><summary>管理…</summary><div id="gitlab-account-manage-actions" class="connection-manage-actions menu-surface"><button id="gitlab-logout" class="text-button danger-text" type="button" hidden>退出登录</button><button id="gitlab-edit-application" class="text-button" type="button" hidden>修改应用配置</button></div></details>
          </div>
          <section id="gitlab-account-choice" class="connection-inline-panel" aria-label="连接 GitLab 账号" hidden>
            <p id="gitlab-account-choice-hint" class="quiet"></p>
            <a id="gitlab-switch-account" class="secondary-button" target="_blank" rel="noopener noreferrer">前往 GitLab 切换账号 ↗</a>
            <p id="gitlab-account-switch-help" class="quiet">在 GitLab 网页退出当前账号并登录另一个，再返回授权。</p>
          </section>
          <div id="gitlab-account-actions" class="connection-account-actions"><button id="gitlab-login" class="secondary-button" type="button">登录 GitLab</button><button id="gitlab-cancel" class="text-button" type="button" hidden>取消本次登录</button></div>
          <a id="gitlab-login-link" target="_blank" rel="noopener noreferrer" hidden>打开 GitLab 授权页面 ↗</a>

        </div>`,
  "gitlab-app-config-row": `<div id="gitlab-app-config-row" class="connection-field connection-field-wide">
          <details id="gitlab-advanced" class="connection-advanced">
            <summary id="gitlab-advanced-title" aria-controls="gitlab-setup">应用配置</summary>
            <section id="gitlab-setup" class="connection-setup gitlab-setup" aria-labelledby="gitlab-setup-title" hidden>
            </section>
          </details>
        </div>`
};

export const gitlabNotificationsHTML = `<div id="notification-panel-gitlab" aria-label="GitLab 通知设置">
            <section class="workspace-form notification-settings" aria-label="GitLab 通知设置">
              <fieldset id="gitlab-shared-fields">
                <div class="notification-settings-row">
                  <div hidden><label for="gitlab-connection">平台</label><select id="gitlab-connection" aria-describedby="gitlab-notification-account" class="field-control"></select><p id="gitlab-notification-account" class="quiet" role="status"></p></div>
                  <div hidden><select id="gitlab-target" disabled aria-label="固定接收者" class="field-control"></select></div>
                </div>
              </fieldset>
              <details id="gitlab-todos-settings" class="notification-channel">
                <summary id="gitlab-todos-summary" class="notification-settings-heading"><label class="workspace-check"><input id="gitlab-todos-enabled" type="checkbox" aria-label="启用我的待办"></label><span class="notification-channel-disclosure"><span id="gitlab-todos-title" class="notification-channel-title">我的待办</span><span id="gitlab-todos-state" class="quiet" role="status"></span></span></summary>
                <section id="gitlab-todos" class="notification-channel-body" aria-labelledby="gitlab-todos-title">
                  <fieldset id="gitlab-todos-fields">
                    <p class="quiet">接收账号下所有项目的待办，不受「项目活动」所选项目限制。</p>
                    <div class="gitlab-events-type-heading"><span id="gitlab-todos-reasons-label">接收原因</span><label class="workspace-check"><input id="gitlab-todos-all-reasons" type="checkbox" aria-label="全选接收原因">全选</label></div>
                    <div class="gitlab-events-types" role="group" aria-labelledby="gitlab-todos-reasons-label">
                      <label class="workspace-check"><input id="gitlab-todos-reason-mentioned" type="checkbox" value="mentioned">@我</label>
                      <label class="workspace-check"><input id="gitlab-todos-reason-assigned" type="checkbox" value="assigned">指派给我</label>
                      <label class="workspace-check"><input id="gitlab-todos-reason-review_requested" type="checkbox" value="review_requested">请求我评审</label>
                      <label class="workspace-check"><input id="gitlab-todos-reason-other" type="checkbox" value="other">其他待办</label>
                    </div>
                    <div class="gitlab-events-type-heading"><span id="gitlab-todos-types-label">对象类型</span><label class="workspace-check"><input id="gitlab-todos-all-types" type="checkbox" aria-label="全选对象类型">全选</label></div>
                    <div class="gitlab-events-types" role="group" aria-labelledby="gitlab-todos-types-label">
                      <label class="workspace-check"><input id="gitlab-todos-type-merge_request" type="checkbox" value="merge_request">MR</label>
                      <label class="workspace-check"><input id="gitlab-todos-type-work_item" type="checkbox" value="work_item">工作项</label>
                    </div>
                  </fieldset>
                  <div class="gitlab-events-actions">
                    <span id="gitlab-todos-feedback" class="gitlab-events-feedback" role="status" aria-live="polite"></span>
                  </div>
                  <p id="gitlab-todos-action-hint" class="quiet"></p>
                  <p id="gitlab-todos-error" class="form-error" role="alert" hidden></p>
                </section>
              </details>
              <details id="gitlab-events-settings" class="notification-channel">
                <summary id="gitlab-events-summary" class="notification-settings-heading"><label class="workspace-check"><input id="gitlab-events-enabled" type="checkbox" aria-label="启用项目活动"></label><span class="notification-channel-disclosure"><span id="gitlab-events-title" class="notification-channel-title">项目活动</span><span id="gitlab-events-state" class="quiet" role="status"></span></span></summary>
                <section id="gitlab-events" class="notification-channel-body" aria-labelledby="gitlab-events-title" hidden>
                  <fieldset id="gitlab-events-fields">
                    <label id="gitlab-project-label">项目</label>
                    <details id="gitlab-project-picker" class="gitlab-project-picker choice-picker">
                      <summary id="gitlab-project-summary" aria-labelledby="gitlab-project-label gitlab-project-summary" aria-describedby="gitlab-project-hint">选择项目</summary>
                      <label for="gitlab-project-search" class="sr-only">搜索项目名称或路径</label>
                      <input id="gitlab-project-search" type="search" placeholder="搜索项目名称或路径" autocomplete="off" maxlength="256" class="field-control">
                      <div id="gitlab-project-options" class="gitlab-project-options" role="group" aria-labelledby="gitlab-project-label"></div>
                      <p id="gitlab-project-status" class="quiet" role="status"></p>
                      <div class="gitlab-project-actions"><button id="gitlab-project-more" type="button" class="text-button" hidden>加载更多</button><button id="gitlab-project-refresh" type="button" class="text-button">刷新项目列表</button></div>
                    </details>
                    <p id="gitlab-project-hint" class="quiet" role="status" hidden></p>
                    <div class="gitlab-events-type-heading"><span id="gitlab-events-types-label">接收哪些活动</span><label class="workspace-check"><input id="gitlab-events-all-types" type="checkbox">全选</label></div>
                    <div id="gitlab-events-types" class="gitlab-events-types" role="group" aria-labelledby="gitlab-events-types-label" aria-describedby="gitlab-events-type-hint">
                      <label class="workspace-check"><input id="gitlab-events-type-opened" type="checkbox" value="merge_request.opened">MR 开启</label>
                      <label class="workspace-check"><input id="gitlab-events-type-merged" type="checkbox" value="merge_request.merged">MR 合并</label>
                      <label class="workspace-check"><input id="gitlab-events-type-closed" type="checkbox" value="merge_request.closed">MR 关闭</label>
                      <label class="workspace-check"><input id="gitlab-events-type-note" type="checkbox" value="note">普通评论</label>
                      <label class="workspace-check"><input id="gitlab-events-type-push" type="checkbox" value="push">Push</label>
                    </div>
                    <p id="gitlab-events-type-hint" class="quiet">普通评论包含 Issue 评论。</p>
                  </fieldset>
                  <div class="gitlab-events-actions">
                    <span id="gitlab-events-feedback" class="gitlab-events-feedback" role="status" aria-live="polite"></span>
                  </div>
                  <p id="gitlab-events-action-hint" class="quiet"></p>
                  <p id="gitlab-events-error" class="form-error" role="alert" hidden></p>
                </section>
              </details>
              <div id="gitlab-attention-slot"></div>
              <details id="gitlab-advanced-settings" class="notification-advanced"><summary>高级设置</summary>
              <div class="notification-settings-row">
                <div><label for="gitlab-backfill">开始接收时间</label><select id="gitlab-backfill" aria-describedby="gitlab-backfill-help" class="field-control"><option value="0">从开启时刻</option><option value="3600">最近 1 小时</option><option value="86400">最近 24 小时</option><option value="custom">指定时间</option></select><div id="gitlab-backfill-locked" class="notification-backfill-locked" aria-describedby="gitlab-backfill-help" hidden><span id="gitlab-backfill-value"></span><small>已锁定</small></div></div>
                <div><label for="gitlab-interval">检查间隔（秒）</label><input id="gitlab-interval" type="number" min="3" max="120" step="1" value="10" title="3～120 秒" aria-describedby="gitlab-interval-hint" class="field-control"></div>
              </div>
              <div id="gitlab-backfill-custom" hidden><label id="gitlab-backfill-start-label" for="gitlab-backfill-start">起始时间</label><span class="date-time-field"><input id="gitlab-backfill-start" type="text" aria-describedby="gitlab-backfill-help gitlab-backfill-error" class="field-control" autocomplete="off" spellcheck="false" placeholder="YYYY-MM-DD HH:mm:ss"><button id="gitlab-backfill-start-toggle" class="date-time-toggle" type="button" aria-label="选择 GitLab 接收起始时间"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="15" rx="2"/><path d="M8 3v4m8-4v4M4 10h16"/></svg></button></span></div>
              <p id="gitlab-backfill-help" class="quiet">首次开启后固定接收起点。</p>
              <p id="gitlab-backfill-error" class="form-error" role="alert" hidden></p>
              <p id="gitlab-interval-hint" class="quiet sr-only">房间未打开或操作中时，每 120 秒检查，恢复后投递。</p>
              </details>
              <div class="gitlab-events-actions notification-settings-actions form-actions"><button id="gitlab-save" class="primary" type="button">保存设置</button><p id="gitlab-feedback" class="quiet" role="status" aria-live="polite"></p></div>
              <details id="gitlab-sync-status" class="gitlab-events-records"><summary>同步与诊断</summary><button id="gitlab-sync" class="text-button" type="button">立即同步</button>
                <dl class="notification-sync-list">
                  <div><dt>我的待办</dt><dd id="gitlab-todos-status" class="quiet"></dd></div>
                  <div><dt>项目活动</dt><dd id="gitlab-events-status" class="quiet"></dd></div>
                </dl>
                <button id="gitlab-manage-platforms" class="text-button" type="button">管理平台 ↗</button>
              </details>
            </section>
          </div>`;
