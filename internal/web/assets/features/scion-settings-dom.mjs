// Scion owns these forms; only the shared mounting slots live in index.html.
export const scionConnectionHTML = `<div id="connection-scion-row" class="connection-field connection-field-wide" hidden>
          <div id="connection-scion-choice" hidden><label for="connection-scion-profile">账号</label><select id="connection-scion-profile" aria-describedby="connection-scion-account platforms-feedback" class="field-control"></select></div>
          <div class="connection-identity-row">
            <div class="connection-identity-copy"><p class="connection-section-label">账号</p><p id="connection-scion-account" class="connection-account" role="status" aria-live="polite">填写实例地址后自动检测账号。</p></div>
            <details id="connection-scion-manage" class="connection-manage" hidden><summary>管理…</summary><div id="connection-scion-manage-actions" class="connection-manage-actions menu-surface"><button id="connection-scion-reverify" class="text-button" type="button" hidden>重新核验</button><button id="connection-scion-logout" class="text-button danger-text" type="button" hidden>退出登录</button></div></details>
          </div>
          <p id="connection-scion-status" class="scion-account-status quiet" role="status" aria-live="polite" hidden></p>
          <div id="connection-scion-actions" class="connection-account-actions">
            <button id="connection-scion-login-open" class="secondary-button" type="button" aria-controls="connection-scion-login-panel" aria-expanded="false">登录</button>
            <button id="connection-scion-detect" class="text-button" type="button">刷新账号</button>
            <button id="connection-scion-cancel" class="text-button" type="button" hidden>取消本次登录</button>
          </div>
          <section id="connection-scion-login-panel" class="scion-login-panel" aria-label="使用 PAT 登录" hidden>
            <div class="connection-pat-heading"><label for="connection-scion-pat">访问令牌（PAT）</label><a id="connection-scion-pat-link" target="_blank" rel="noopener noreferrer" hidden>查看或创建 PAT ↗</a></div>
            <input id="connection-scion-pat" type="password" autocomplete="new-password" spellcheck="false" placeholder="填写此实例的 Scion PAT" class="field-control">
            <p class="quiet">登录成功后，保存平台并核对本次接入结果。</p>
            <div class="connection-account-actions"><button id="connection-scion-login" class="secondary-button" type="button">登录</button><button id="connection-scion-login-dismiss" class="text-button" type="button">取消</button></div>
          </section>
          <details id="connection-scion-advanced" class="connection-advanced">
            <summary>高级设置</summary>
            <label for="connection-scion-executable">Scion CLI 路径</label><input id="connection-scion-executable" aria-describedby="connection-scion-cli-hint platforms-feedback" spellcheck="false" placeholder="自动检测 teamx-scion / scn，也可填写绝对路径" class="field-control">
            <p id="connection-scion-cli-hint" class="quiet">使用 TeamX 服务所在机器上的 Scion CLI，登录凭据由 CLI 管理。</p>
          </details>
        </div>`;

export const scionNotificationsHTML = `<div id="notification-panel-workitems" hidden>
            <section class="workspace-form notification-settings" aria-label="Scion Issue 新建通知设置">
              <details id="scion-issue-settings" class="notification-channel" open>
                <summary class="notification-settings-heading"><label class="workspace-check"><input id="scion-enabled" type="checkbox" aria-label="启用 Issue 新建通知"></label><span class="notification-channel-disclosure"><span id="scion-issue-title" class="notification-channel-title">Issue 新建通知</span></span></summary>
                <section class="notification-channel-body" aria-labelledby="scion-issue-title">
                  <p class="quiet">仅接收查询时仍为 open 的 Issue 新建通知，不含评论、Review 和评审动态。</p>
                  <label id="scion-repository-label" for="scion-repository-search">仓库</label><input id="scion-repository" class="field-control" aria-label="已选仓库" readonly hidden>
                  <details id="scion-repository-picker" class="gitlab-project-picker choice-picker">
                    <summary id="scion-repository-summary" aria-describedby="scion-repository-status">选择仓库</summary>
                    <input id="scion-repository-search" type="search" placeholder="筛选仓库名称或简介；也可输入组织/仓库前缀" aria-label="筛选 Scion 仓库" autocomplete="off" class="field-control">
                    <p id="scion-repository-status" class="quiet" role="status" aria-live="polite"></p>
                    <div id="scion-repository-options" class="gitlab-project-options" aria-label="可选仓库"></div>
                    <div class="gitlab-project-actions"><button id="scion-repository-more" class="text-button" type="button" hidden>加载更多</button><button id="scion-repository-refresh" class="text-button" type="button">刷新列表</button></div>
                  </details>
                  <button id="scion-verify" class="text-button" type="button">验证仓库</button>
                  <p class="quiet">保存后仓库固定。</p>
                  <div id="scion-workspace-option" hidden><label class="workspace-check"><input id="scion-workspace-enabled" type="checkbox" aria-describedby="scion-workspace-help">同时设为工作仓库</label><p id="scion-workspace-help" class="quiet"></p></div>
                </section>
              </details>
              <div id="scion-attention-slot"></div>
              <details id="scion-advanced-settings" class="notification-advanced"><summary>高级设置</summary>
                <div class="notification-settings-row">
                  <div><label for="scion-backfill">开始接收时间</label><select id="scion-backfill" aria-describedby="scion-backfill-help" class="field-control"><option value="0">从开启时刻</option><option value="86400">最近 24 小时</option><option value="custom">指定时间</option></select><div id="scion-backfill-locked" class="notification-backfill-locked" aria-describedby="scion-backfill-help" hidden><span id="scion-backfill-value"></span><small>已锁定</small></div></div>
                  <div><label for="scion-interval">检查间隔（秒）</label><input id="scion-interval" class="field-control" type="number" min="3" max="3600" step="1" value="10" title="3～3600 秒" aria-describedby="scion-interval-hint"><p id="scion-interval-hint" class="quiet" role="status">3～3600 秒，默认 10 秒。</p></div>
                </div>
                <div id="scion-backfill-custom" hidden><label for="scion-backfill-start">起始时间</label><span class="date-time-field"><input id="scion-backfill-start" type="text" aria-describedby="scion-backfill-help scion-backfill-error" class="field-control" autocomplete="off" spellcheck="false" placeholder="YYYY-MM-DD HH:mm:ss"><button id="scion-backfill-start-toggle" class="date-time-toggle" type="button" aria-label="选择 Scion 接收起始时间"><svg viewBox="0 0 24 24" aria-hidden="true"><rect x="4" y="5" width="16" height="15" rx="2"/><path d="M8 3v4m8-4v4M4 10h16"/></svg></button></span></div>
                <p id="scion-backfill-help" class="quiet">首次开启后固定接收起点。</p>
                <p id="scion-backfill-error" class="form-error" role="alert" hidden></p>
              </details>
              <p id="scion-unsaved" class="quiet"></p>
              <div class="gitlab-events-actions notification-settings-actions form-actions"><button id="scion-save" class="primary" type="button">保存设置</button><p id="scion-feedback" class="quiet" role="status" aria-live="polite"></p></div>
              <p id="scion-workspace-status" class="quiet" role="status" hidden></p><button id="scion-workspace-retry" class="text-button" type="button" hidden>重试工作仓库</button>
              <p id="scion-error" class="form-error" role="alert" hidden></p>
              <details id="scion-sync-status" class="gitlab-events-records"><summary>同步与诊断</summary><button id="scion-sync" class="text-button" type="button">立即同步</button>
                <p id="scion-status" class="quiet" role="status"></p><p id="scion-expiry" class="quiet"></p>
                <button id="scion-reload" class="text-button" type="button">重新读取</button>
              </details>
            </section>
          </div>`;
