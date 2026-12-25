'use strict';

const API_BASE = '';
let trafficData = [];
let rulesData = [];
let selectedId = null;
let wsConn = null;
let isPaused = false;
let currentTab = 'traffic';
let logEnabled = false;

// DOM elements
const trafficList = document.getElementById('trafficList');
const trafficDetail = document.getElementById('trafficDetail');
const trafficCount = document.getElementById('trafficCount');
const searchInput = document.getElementById('searchInput');
const clearBtn = document.getElementById('clearBtn');
const pauseBtn = document.getElementById('pauseBtn');
const liveBtn = document.getElementById('liveBtn');
const refreshTrafficBtn = document.getElementById('refreshTrafficBtn');
const searchChipsEl = document.getElementById('searchChips');
const searchHelpBtn = document.getElementById('searchHelpBtn');
const searchHelpPopup = document.getElementById('searchHelp');
const rulesList = document.getElementById('rulesList');
const addRuleBtn = document.getElementById('addRuleBtn');
const saveRulesBtn = document.getElementById('saveRulesBtn');
const logToggleBtn = document.getElementById('logToggleBtn');
const saveLogBtn = document.getElementById('saveLogBtn');
const logPatterns = document.getElementById('logPatterns');
const logFilePath = document.getElementById('logFilePath');
const logStatusText = document.getElementById('logStatusText');
const bodyLimitMB = document.getElementById('bodyLimitMB');
const saveBodyLimitBtn = document.getElementById('saveBodyLimitBtn');

addRuleBtn.addEventListener('click', () => openRuleModal(null));
const ruleModal = document.getElementById('ruleModal');
const modalTitle = document.getElementById('modalTitle');
const modalClose = document.getElementById('modalClose');
const modalCancel = document.getElementById('modalCancel');
const modalSave = document.getElementById('modalSave');

// Tab switching
document.querySelectorAll('.nav-btn').forEach(btn => {
    btn.addEventListener('click', () => {
        document.querySelectorAll('.nav-btn').forEach(b => b.classList.remove('active'));
        document.querySelectorAll('.tab-content').forEach(t => t.classList.remove('active'));
        btn.classList.add('active');
        document.getElementById(`tab-${btn.dataset.tab}`).classList.add('active');
        currentTab = btn.dataset.tab;

        if (currentTab === 'traffic' && trafficData.length === 0) {
            loadTraffic();
        } else if (currentTab === 'rules') {
            loadRules();
        } else if (currentTab === 'settings') {
            loadLogging();
            loadBodyLimit();
        }
    });
});

// Search: 输入时重新渲染列表 + chip 反馈
searchInput.addEventListener('input', () => {
    renderTrafficList();
});

// 按 Enter 不刷新页面
searchInput.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') e.preventDefault();
});

searchHelpBtn.addEventListener('click', (e) => {
    e.preventDefault();
    searchHelpPopup.style.display = (searchHelpPopup.style.display === 'block') ? 'none' : 'block';
});
document.addEventListener('click', (e) => {
    if (!e.target.closest('#searchHelp') && !e.target.closest('#searchHelpBtn')) {
        searchHelpPopup.style.display = 'none';
    }
});
// Clear traffic
clearBtn.addEventListener('click', async () => {
    await fetch(`${API_BASE}/api/traffic`, { method: 'DELETE' });
    trafficData = [];
    renderTrafficList();
    trafficDetail.innerHTML = '<div class="empty-state">选择一条记录查看详情</div>';
});

// Pause/Resume
pauseBtn.addEventListener('click', () => {
    isPaused = !isPaused;
    pauseBtn.textContent = isPaused ? '继续' : '暂停';
    pauseBtn.classList.toggle('btn-danger', isPaused);
});

// 实时推送开关：默认关闭，手动开启才建 WS，关闭即断 WS，不再自动重连。
let liveEnabled = false;
let liveWant = false; // 用户意图：是否想保持连接（用于断线重连判断）
function setLiveButton() {
    if (liveEnabled) {
        liveBtn.textContent = '实时推送 ✓';
        liveBtn.classList.add('btn-live-on');
    } else {
        liveBtn.textContent = '实时推送';
        liveBtn.classList.remove('btn-live-on');
    }
}
liveBtn.addEventListener('click', () => {
    if (liveEnabled) {
        liveWant = false;
        disconnectWebSocket();
    } else {
        liveWant = true;
        connectWebSocket();
    }
    setLiveButton();
});

// Manual refresh
refreshTrafficBtn.addEventListener('click', () => loadTraffic());

// Load traffic
async function loadTraffic() {
    try {
        const res = await fetch(`${API_BASE}/api/traffic`);
        trafficData = await res.json();
        renderTrafficList();
    } catch (e) {
        console.error('Load traffic:', e);
    }
}

// Load rules
async function loadRules() {
    try {
        const res = await fetch(`${API_BASE}/api/rules`);
        rulesData = await res.json();
        renderRulesList();
    } catch (e) {
        console.error('Load rules:', e);
    }
}

// ---- 日志白名单 ----

async function loadBodyLimit() {
    try {
        const res = await fetch(`${API_BASE}/api/settings`);
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        if (bodyLimitMB) bodyLimitMB.value = data.body_limit_mb;
    } catch (e) {
        console.error('Load body settings:', e);
    }
}

async function saveBodyLimit() {
    try {
        const limit = Number(bodyLimitMB.value);
        if (!Number.isInteger(limit) || limit < 1 || limit > 256) {
            showToast('正文上限需为 1–256 MB 的整数');
            return;
        }
        const res = await fetch(`${API_BASE}/api/settings`, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ body_limit_mb: limit })
        });
        if (!res.ok) throw new Error(await res.text());
        const data = await res.json();
        bodyLimitMB.value = data.body_limit_mb;
        showToast('正文设置已保存');
    } catch (e) {
        console.error('Save body settings:', e);
        showToast('保存失败');
    }
}

async function loadLogging() {
    try {
        const res = await fetch(`${API_BASE}/api/logging`);
        const data = await res.json();
        logEnabled = !!data.enabled;
        if (logPatterns) logPatterns.value = (data.patterns || []).join('\n');
        if (logFilePath) logFilePath.textContent = data.log_file || 'logs/app.log';
        updateLogButton();
    } catch (e) {
        console.error('Load logging:', e);
    }
}

async function saveLogging() {
    try {
        const patterns = (logPatterns.value || '').split('\n').map(s => s.trim()).filter(Boolean);
        const res = await fetch(`${API_BASE}/api/logging`, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ patterns })
        });
        const data = await res.json();
        logEnabled = !!data.enabled;
        if (logFilePath) logFilePath.textContent = data.log_file || 'logs/app.log';
        updateLogButton();
        showToast('日志配置已保存');
    } catch (e) {
        console.error('Save logging:', e);
        showToast('保存失败');
    }
}

function updateLogButton() {
    if (logToggleBtn) {
        if (logEnabled) {
            logToggleBtn.textContent = '暂停日志';
            logToggleBtn.classList.add('btn-success');
        } else {
            logToggleBtn.textContent = '启用日志';
            logToggleBtn.classList.remove('btn-success');
        }
    }
    if (logStatusText) {
        logStatusText.textContent = logEnabled ? '已启用' : '已暂停';
        logStatusText.style.color = logEnabled ? 'var(--success)' : 'var(--danger)';
    }
}

logToggleBtn.addEventListener('click', async () => {
    const target = !logEnabled;
    try {
        const res = await fetch(`${API_BASE}/api/logging`, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ enabled: target })
        });
        const data = await res.json();
        logEnabled = !!data.enabled;
        updateLogButton();
        showToast(logEnabled ? '日志已启用' : '日志已暂停');
    } catch (e) {
        console.error('Toggle logging:', e);
        showToast('操作失败');
    }
});

saveLogBtn.addEventListener('click', saveLogging);
saveBodyLimitBtn.addEventListener('click', saveBodyLimit);

// Render traffic list
function renderTrafficList() {
    const tokens = parseSearchTokens(searchInput.value);
    const filtered = trafficData.filter(item => matchSearch(item, tokens));

    trafficCount.textContent = `${filtered.length} 条记录`;
    renderSearchChips(tokens);

    if (filtered.length === 0) {
        trafficList.innerHTML = '<div class="empty-state">暂无记录</div>';
        return;
    }

    let html = '';
    filtered.slice().reverse().forEach(item => {
        const statusClass = getStatusClass(item.status_code);
        const itemClass = item.blocked ? 'blocked' : item.mocked ? 'mocked' : item.hooked ? 'hooked' : '';
        const selected = item.id === selectedId ? 'selected' : '';
        const methodClass = `method-${item.method}` === '' ? 'method-other' : `method-${item.method}`;
        const durNum = Number(item.duration) || 0;
        const durClass = durNum >= 1000 ? 'slow' : durNum >= 300 ? 'mid' : '';
        const hookBadge = item.blocked ? '<span class="tag tag-blocked">阻断</span>'
            : item.mocked ? '<span class="tag tag-mocked">Mock</span>'
            : item.hooked ? '<span class="tag tag-hooked">已拦截</span>' : '';

        html += `
            <div class="traffic-item ${itemClass} ${selected}" data-id="${item.id}">
                <span class="method ${methodClass}">${item.method}</span>
                <span class="status-code ${statusClass}">${item.status_code ?? '—'}</span>
                <span class="url" title="${escapeHtml(item.url)}">${escapeHtml(item.url)}</span>
                ${hookBadge}
                <span class="duration ${durClass}">${item.duration}ms</span>
            </div>
        `;
    });

    trafficList.innerHTML = `<div class="traffic-head">
        <span class="th th-method">方法</span>
        <span class="th th-status">状态</span>
        <span class="th th-url">URL</span>
        <span class="th th-dur">耗时</span>
    </div>` + html;

    trafficList.querySelectorAll('.traffic-item').forEach(item => {
        item.addEventListener('click', () => {
            const id = item.dataset.id;
            selectedId = id;
            trafficList.querySelectorAll('.traffic-item').forEach(i => i.classList.remove('selected'));
            item.classList.add('selected');
            showTrafficDetail(id);
        });
    });
}

// Show traffic detail
function showTrafficDetail(id) {
    const item = trafficData.find(t => t.id === id);
    if (!item) return;

    let html = `
        <div class="detail-header">
            <div class="detail-title">
                <span class="method method-${item.method}">${item.method}</span>
                <span class="status-code ${getStatusClass(item.status_code)}">${item.status_code ?? '—'}${item.status_code ? ' ' + httpStatusText(item.status_code) : ''}</span>
                ${item.blocked ? '<span class="tag tag-blocked">阻断</span>' : ''}
                ${item.mocked ? '<span class="tag tag-mocked">Mock</span>' : ''}
                ${item.hooked && !item.blocked && !item.mocked ? '<span class="tag tag-hooked">已拦截</span>' : ''}
            </div>
            <div class="copy-menu">
                <button class="btn btn-sm" id="copyToggle-${item.id}" onclick="toggleCopyMenu('copyDropdown-${item.id}', 'copyToggle-${item.id}')" title="选择复制内容">复制 ▾</button>
                <div class="copy-dropdown" id="copyDropdown-${item.id}" style="display:none;">
                    <div class="copy-item" onclick="copyMenuCopy('json','${item.id}','copyDropdown-${item.id}')">原始 JSON（ws 推送格式）</div>
                    <div class="copy-item" onclick="copyMenuCopy('text','${item.id}','copyDropdown-${item.id}')">纯文本（带字段名）</div>
                    <div class="copy-item" onclick="copyMenuCopy('url','${item.id}','copyDropdown-${item.id}')">仅 URL</div>
                </div>
            </div>
        </div>
        <div class="detail-section">
            <h4>General</h4>
            <div class="detail-row">
                <span class="detail-label">URL</span>
                <span class="detail-value">${escapeHtml(item.url)}</span>
            </div>
            <div class="detail-row">
                <span class="detail-label">Method</span>
                <span class="detail-value">${item.method}</span>
            </div>
            <div class="detail-row">
                <span class="detail-label">Status</span>
                <span class="detail-value">${item.status_code ?? '—'}${item.status_code ? ' ' + httpStatusText(item.status_code) : ''}</span>
            </div>
            <div class="detail-row">
                <span class="detail-label">Duration</span>
                <span class="detail-value">${item.duration}ms</span>
            </div>
        </div>
    `;

    if (item.req_headers && Object.keys(item.req_headers).length > 0) {
        html += '<div class="detail-section"><h4>Request Headers</h4>';
        for (const [k, v] of Object.entries(item.req_headers)) {
            html += `<div class="detail-row"><span class="detail-label">${escapeHtml(k)}</span><span class="detail-value">${escapeHtml(v)}</span></div>`;
        }
        html += '</div>';
    }

    if (item.req_body) {
        html += `<div class="detail-section"><h4>Request Body</h4><div class="detail-body">${escapeHtml(item.req_body)}</div></div>`;
    }

    if (item.resp_headers && Object.keys(item.resp_headers).length > 0) {
        html += '<div class="detail-section"><h4>Response Headers</h4>';
        for (const [k, v] of Object.entries(item.resp_headers)) {
            html += `<div class="detail-row"><span class="detail-label">${escapeHtml(k)}</span><span class="detail-value">${escapeHtml(v)}</span></div>`;
        }
        html += '</div>';
    }

    if (item.resp_body_base64) {
        if (item.resp_body_binary) {
            html += renderBinaryBody('Response Body', item.resp_body_base64, item.resp_headers, item.id, item.resp_body_notice);
        } else {
            html += renderMediaBody('Response Body', item.resp_body_base64, item.resp_headers, item.id);
        }
    } else if (item.resp_body) {
        const notice = item.resp_body_notice ? renderBodyNotice(item.resp_body_notice) : '';
        html += `<div class="detail-section"><h4>Response Body <button class="copy-section-btn" onclick="copyRespBody('${item.id}')">复制</button></h4>${notice}<div class="detail-body">${tryFormatJson(item.resp_body)}</div></div>`;
    } else if (item.resp_body_notice || item.resp_body_incomplete) {
        const notice = item.resp_body_notice || '响应体未完整采集，无法显示内容。';
        html += `<div class="detail-section"><h4>Response Body</h4>${renderBodyNotice(notice)}</div>`;
    } else if (item.status_code) {
        const emptyHint = item.status_code === 304 ? '304 Not Modified'
            : item.status_code === 204 ? '204 No Content'
            : `状态码 ${item.status_code}`;
        html += `<div class="detail-section"><h4>Response Body</h4><div class="detail-body detail-body-empty">（空响应体 · ${escapeHtml(emptyHint)}，无内容可显示）</div></div>`;
    }

    trafficDetail.innerHTML = html;
    bindMediaPreview();
}

// Render rules list
function renderRulesList() {
    if (rulesData.length === 0) {
        rulesList.innerHTML = '<div class="empty-state">暂无规则，点击新建规则开始使用</div>';
        return;
    }

    let html = '';
    rulesData.forEach(rule => {
        const actionLabels = {
            'modify_response': '修改响应',
            'modify_request': '修改请求',
            'mock': 'Mock',
            'block': '阻断',
            'redirect': '重定向请求'
        };
        const matchTypeText = {
            'url_contains': 'URL 包含',
            'url_regex': 'URL 正则',
            'url_exact': 'URL 精确',
            'header_contains': 'HEADER 包含'
        };
        const fwdOn = rule.forward && rule.forward.url;
        const fwdRespOn = rule.forward && (rule.forward.response_url || rule.forward.include_response);
        const fwdBadge = fwdOn
            ? `<span class="rule-badge rule-fwd" title="请求转发: ${escapeHtml(rule.forward.url)}">⟳ 转发${fwdRespOn ? ' +响应' : ''}</span>`
            : '';
        const actionBadge = `<span class="rule-badge rule-action-${rule.action}">${actionLabels[rule.action] || rule.action}</span>`;

        html += `
            <div class="rule-item action-${rule.action} ${rule.enabled ? '' : 'disabled'}">
                <label class="rule-toggle">
                    <input type="checkbox" ${rule.enabled ? 'checked' : ''} data-id="${rule.id}" class="rule-toggle-input">
                    <span class="toggle-slider"></span>
                </label>
                <div class="rule-info">
                    <div class="rule-name">${escapeHtml(rule.name)}</div>
                    <div class="rule-meta">
                        <span class="rule-match"><span class="muted">${matchTypeText[rule.match.type] || rule.match.type}</span> ${escapeHtml(rule.match.value)}</span>
                        <span class="rule-arrow">→</span>
                        ${actionBadge}
                        ${fwdBadge}
                    </div>
                </div>
                <div class="rule-actions">
                    <button class="btn btn-sm" data-id="${rule.id}" data-action="edit">编辑</button>
                    <button class="btn btn-sm btn-danger" data-id="${rule.id}" data-action="delete">删除</button>
                </div>
            </div>
        `;
    });

    rulesList.innerHTML = html;

    const rulesCountEl = document.getElementById('rulesCount');
    if (rulesCountEl) rulesCountEl.textContent = `${rulesData.length} 条规则`;

    // Bind toggle events
    rulesList.querySelectorAll('.rule-toggle-input').forEach(input => {
        input.addEventListener('change', async (e) => {
            const id = e.target.dataset.id;
            await fetch(`${API_BASE}/api/rules/${id}/toggle`, { method: 'PUT' });
            loadRules();
        });
    });

    // Bind edit/delete events
    rulesList.querySelectorAll('[data-action]').forEach(btn => {
        btn.addEventListener('click', (e) => {
            const id = e.target.dataset.id;
            const action = e.target.dataset.action;
            if (action === 'edit') {
                openRuleModal(id);
            } else if (action === 'delete') {
                deleteRule(id);
            }
        });
    });
}

// Rule modal
let editingRuleId = null;

function openRuleModal(ruleId) {
    editingRuleId = ruleId;
    const rule = ruleId ? rulesData.find(r => r.id === ruleId) : null;

    modalTitle.textContent = rule ? '编辑规则' : '新建规则';

    document.getElementById('ruleName').value = rule ? rule.name : '';
    document.getElementById('ruleMatchType').value = rule ? rule.match.type : 'url_contains';
    document.getElementById('ruleMatchValue').value = rule ? rule.match.value : '';
    document.getElementById('ruleAction').value = rule ? rule.action : 'modify_response';

    // Fill config based on action
    if (rule) {
        fillActionConfig(rule);
    } else {
        // 新建时重置所有动态表单与转发面板
        document.getElementById('modRespBodyReplace').value = '';
        document.getElementById('modRespHeaders').value = '';
        document.getElementById('modReqBodyReplace').value = '';
        document.getElementById('modReqHeaders').value = '';
        document.getElementById('mockStatusCode').value = 200;
        document.getElementById('mockContentType').value = 'application/json';
        document.getElementById('mockBody').value = '';
        document.getElementById('blockStatusCode').value = 403;
        document.getElementById('redirectUrl').value = '';
        resetForwardConfig();
    }

    updateActionConfigVisibility();
    ruleModal.style.display = 'flex';
}

function fillActionConfig(rule) {
    switch (rule.action) {
        case 'modify_response':
            const respReplaces = (rule.modify_response?.body_replace || []).map(r => `${r.match}==>${r.replace}`).join('\n');
            document.getElementById('modRespBodyReplace').value = respReplaces;
            const respHeaders = Object.entries(rule.modify_response?.header_replace || {}).map(([k,v]) => `${k}: ${v}`).join('\n');
            document.getElementById('modRespHeaders').value = respHeaders;
            break;
        case 'modify_request':
            const reqReplaces = (rule.modify_request?.body_replace || []).map(r => `${r.match}==>${r.replace}`).join('\n');
            document.getElementById('modReqBodyReplace').value = reqReplaces;
            const reqHeaders = Object.entries(rule.modify_request?.header_replace || {}).map(([k,v]) => `${k}: ${v}`).join('\n');
            document.getElementById('modReqHeaders').value = reqHeaders;
            break;
        case 'mock':
            document.getElementById('mockStatusCode').value = rule.mock?.status_code || 200;
            document.getElementById('mockContentType').value = rule.mock?.headers?.['Content-Type'] || 'application/json';
            document.getElementById('mockBody').value = rule.mock?.body || '';
            break;
        case 'block':
            document.getElementById('blockStatusCode').value = rule.block?.status_code || 403;
            break;
        case 'redirect':
            document.getElementById('redirectUrl').value = rule.redirect?.url || '';
            break;
    }

    // Forward 是附加能力，独立于主动作，任何动作都可勾选。
    fillForwardConfig(rule);
}

function fillForwardConfig(rule) {
    const fwd = rule?.forward;
    const on = !!(fwd && fwd.url);
    document.getElementById('forwardEnabled').checked = on;
    document.getElementById('forward-detail').style.display = on ? 'block' : 'none';
    document.getElementById('forwardUrl').value = fwd?.url || '';
    document.getElementById('forwardMethod').value = fwd?.method || '';
    const fwdHeaders = Object.entries(fwd?.headers || {}).map(([k,v]) => `${k}: ${v}`).join('\n');
    document.getElementById('forwardHeaders').value = fwdHeaders;
    // 老数据若仅勾了 include_response 但没填 response_url，兼容填入 url。
    const fwdRespUrl = fwd?.response_url || (fwd?.include_response ? (fwd?.url || '') : '');
    document.getElementById('forwardRespUrl').value = fwdRespUrl;
}

function resetForwardConfig() {
    document.getElementById('forwardEnabled').checked = false;
    document.getElementById('forward-detail').style.display = 'none';
    document.getElementById('forwardUrl').value = '';
    document.getElementById('forwardMethod').value = '';
    document.getElementById('forwardHeaders').value = '';
    document.getElementById('forwardRespUrl').value = '';
}

function updateActionConfigVisibility() {
    const action = document.getElementById('ruleAction').value;
    document.querySelectorAll('.action-config').forEach(el => el.style.display = 'none');
    const target = document.getElementById(`config-${action}`);
    if (target) target.style.display = 'block';
}

document.getElementById('ruleAction').addEventListener('change', updateActionConfigVisibility);

document.getElementById('forwardEnabled').addEventListener('change', (e) => {
    document.getElementById('forward-detail').style.display = e.target.checked ? 'block' : 'none';
});

modalClose.addEventListener('click', () => ruleModal.style.display = 'none');
modalCancel.addEventListener('click', () => ruleModal.style.display = 'none');

modalSave.addEventListener('click', async () => {
    const rule = collectRuleFromForm();
    if (!rule) return;

    if (editingRuleId) {
        rule.id = editingRuleId;
        await fetch(`${API_BASE}/api/rules/${editingRuleId}`, {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(rule)
        });
    } else {
        rule.id = `rule_${Date.now()}`;
        await fetch(`${API_BASE}/api/rules`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify(rule)
        });
    }

    ruleModal.style.display = 'none';
    loadRules();
});

function collectRuleFromForm() {
    const name = document.getElementById('ruleName').value.trim();
    const matchType = document.getElementById('ruleMatchType').value;
    const matchValue = document.getElementById('ruleMatchValue').value.trim();
    const action = document.getElementById('ruleAction').value;

    if (!name || !matchValue) {
        alert('请填写规则名称和匹配值');
        return null;
    }

    const rule = {
        id: '',
        name,
        enabled: true,
        priority: rulesData.length + 1,
        match: { type: matchType, value: matchValue },
        action
    };

    switch (action) {
        case 'modify_response':
            rule.modify_response = buildModifyConfig('Resp');
            break;
        case 'modify_request':
            rule.modify_request = buildModifyConfig('Req');
            break;
        case 'mock':
            rule.mock = {
                status_code: parseInt(document.getElementById('mockStatusCode').value) || 200,
                headers: { 'Content-Type': document.getElementById('mockContentType').value },
                body: document.getElementById('mockBody').value
            };
            break;
        case 'block':
            rule.block = {
                status_code: parseInt(document.getElementById('blockStatusCode').value) || 403,
                body: ''
            };
            break;
        case 'redirect':
            const redirectUrl = document.getElementById('redirectUrl').value.trim();
            if (!redirectUrl) {
                alert('请填写重定向目标 URL');
                return null;
            }
            rule.redirect = { url: redirectUrl };
            break;
    }

    // ⚓ Forward 附加能力，独立于主动作：勾选了就加到 rule上，任何动作都可使用。
    if (document.getElementById('forwardEnabled').checked) {
        const forwardUrl = document.getElementById('forwardUrl').value.trim();
        if (!forwardUrl) {
            alert('请填写转发目标 URL');
            return null;
        }
        const forwardMethod = document.getElementById('forwardMethod').value.trim();
        const fwdHeaderText = document.getElementById('forwardHeaders').value;
        const forwardHeaders = {};
        fwdHeaderText.split('\n').filter(l => l.trim()).forEach(line => {
            const idx = line.indexOf(':');
            if (idx > 0) {
                forwardHeaders[line.substring(0, idx).trim()] = line.substring(idx + 1).trim();
            }
        });
        const fwdRespUrl = document.getElementById('forwardRespUrl').value.trim();
        rule.forward = {
            url: forwardUrl,
            method: forwardMethod,
            headers: forwardHeaders,
            include_response: fwdRespUrl !== '',
            response_url: fwdRespUrl
        };
    }

    return rule;
}

function buildModifyConfig(prefix) {
    const bodyReplaceText = document.getElementById(`mod${prefix}BodyReplace`).value;
    const headerText = document.getElementById(`mod${prefix}Headers`).value;

    const bodyReplace = bodyReplaceText.split('\n').filter(l => l.trim()).map(line => {
        const idx = line.indexOf('==>');
        if (idx === -1) return null;
        return { match: line.substring(0, idx), replace: line.substring(idx + 3), is_regex: false };
    }).filter(Boolean);

    const headerReplace = {};
    headerText.split('\n').filter(l => l.trim()).forEach(line => {
        const idx = line.indexOf(':');
        if (idx > 0) {
            headerReplace[line.substring(0, idx).trim()] = line.substring(idx + 1).trim();
        }
    });

    return { body_replace: bodyReplace, header_replace: headerReplace };
}

async function deleteRule(id) {
    if (!confirm('确定删除此规则？')) return;
    await fetch(`${API_BASE}/api/rules/${id}`, { method: 'DELETE' });
    loadRules();
}

// WebSocket connection
function connectWebSocket() {
    if (wsConn && (wsConn.readyState === WebSocket.OPEN || wsConn.readyState === WebSocket.CONNECTING)) return;

    const protocol = location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${protocol}//${location.host}/api/ws`;

    wsConn = new WebSocket(wsUrl);

    wsConn.onopen = () => {
        console.log('[WS] connected');
        liveEnabled = true;
        setLiveButton();
        document.getElementById('statusDot').className = 'status-dot online';
        document.getElementById('statusText').textContent = '实时推送中';
    };

    wsConn.onmessage = (event) => {
        if (isPaused) return;

        const batch = JSON.parse(event.data);
        batch.forEach(entry => trafficData.push(entry));
        while (trafficData.length > 1000) trafficData.shift();

        if (currentTab === 'traffic') {
            renderTrafficList();
        }
    };

    wsConn.onclose = () => {
        console.log('[WS] disconnected');
        wsConn = null;
        liveEnabled = false;
        setLiveButton();
        document.getElementById('statusDot').className = 'status-dot offline';
        document.getElementById('statusText').textContent = '推送已关闭';
        // 仅在用户仍想保持连接时（外部网络断开等）才自动重连。
        if (liveWant) {
            setTimeout(connectWebSocket, 3000);
        }
    };

    wsConn.onerror = (err) => {
        console.error('[WS] error:', err);
    };
}

function disconnectWebSocket() {
    liveWant = false;
    if (wsConn) {
        try { wsConn.close(); } catch (e) {}
        wsConn = null;
    }
    liveEnabled = false;
    setLiveButton();
    document.getElementById('statusDot').className = 'status-dot offline';
    document.getElementById('statusText').textContent = '推送已关闭';
}

// Helpers

// 多规则搜索：空格分隔多个 token，多个 token 为 OR（任一命中则条目入选）。
// token 可为：
//   foo            URL/方法/状态中子串包含（默认）
//   -foo           不包含 foo（排除，命中则把该条目剔除）
//   method:GET     方法不区分大小写包含/相等
//   status:200 或 status:2xx  状态码精确或前缀通配
//   re:PATTERN     URL/方法/状态/body 按正则匹配
//   -re:PATTERN    正则不匹配
//   blocked  mocked  hooked  仅含指定标记的条目
//   -blocked -mocked -hooked  排除指定标记
//   Cookie:val     请求/响应头中 key 包含 Cookie 且 value 含 val
// 组合参考：多个正常 token 为 OR 任一命中；-token 命中则该条目被剔除。
function parseSearchTokens(raw) {
    return raw.split(/[\s,、]+/).map(s => s.trim()).filter(Boolean);
}

function makeRegexFromToken(t) {
    try { return new RegExp(t); } catch (e) { return null; }
}

function matchSearch(item, tokens) {
    if (!tokens || tokens.length === 0) return true;
    let positives = 0, hitPositive = false;
    for (const raw of tokens) {
        if (raw.startsWith('-')) {
            // 排除型 token：去掉前缀后做“原 token 是否匹配”判定，真匹配 则该条目被剔除。
            if (matchOne(item, raw.slice(1))) return false;
        } else {
            positives++;
            if (matchOne(item, raw)) hitPositive = true;
        }
    }
    return positives === 0 ? true : hitPositive;
}

function matchOne(item, raw) {
    const want = !raw.startsWith('-');
    const t = want ? raw : raw.slice(1);
    let hit;
    if (t.startsWith('re:')) {
        const re = makeRegexFromToken(t.slice(3));
        if (!re) return false;
        hit = re.test(item.url || '') || re.test(item.method || '') ||
              re.test(String(item.status_code || '')) ||
              re.test(item.req_body || '') || re.test(item.resp_body || '');
    } else if (t.startsWith('method:')) {
        const v = t.slice(7).toUpperCase();
        hit = (item.method || '').toUpperCase() === v || (item.method || '').toUpperCase().includes(v);
    } else if (t.startsWith('status:')) {
        const v = t.slice(7);
        const code = String(item.status_code ?? '');
        if (/^\d+xx$/i.test(v)) hit = code.startsWith(v.slice(0, -2));
        else hit = code === v;
    } else if (t === 'blocked' || t === 'mocked' || t === 'hooked') {
        hit = !!item[t];
    } else if (t.includes(':') && !t.startsWith('http')) {
        // key:value 通用：在请求/响应头里找 key 包含 / value 包含
        const idx = t.indexOf(':');
        const k = t.slice(0, idx).toLowerCase();
        const v = t.slice(idx + 1).toLowerCase();
        hit = headerContains(item.req_headers, k, v) || headerContains(item.resp_headers, k, v);
    } else {
        // 默认：URL / 方法 / 状态 中子串包含（不区分大小写）
        const f = t.toLowerCase();
        hit = (item.url || '').toLowerCase().includes(f) ||
              (item.method || '').toLowerCase().includes(f) ||
              String(item.status_code || '').toLowerCase().includes(f);
    }
    return want ? hit : !hit;
}

function headerContains(h, keyPat, valPat) {
    if (!h) return false;
    for (const [k, v] of Object.entries(h)) {
        if (k.toLowerCase().includes(keyPat) && String(v).toLowerCase().includes(valPat)) return true;
    }
    return false;
}

function renderSearchChips(tokens) {
    if (!searchChipsEl) return;
    if (!tokens || tokens.length === 0) {
        searchChipsEl.innerHTML = '';
        return;
    }
    let html = '';
    tokens.forEach((tok, i) => {
        const isExclude = tok.startsWith('-');
        const disp = escapeHtml(tok);
        const cls = isExclude ? 'search-chip search-chip-exclude' : 'search-chip';
        html += `<span class="${cls}" onclick="removeSearchToken(${i})">${disp}<b>×</b></span>`;
    });
    searchChipsEl.innerHTML = html;
}

function removeSearchToken(i) {
    const tokens = parseSearchTokens(searchInput.value);
    tokens.splice(i, 1);
    searchInput.value = tokens.join(' ');
    renderTrafficList();
}

function getStatusClass(code) {
    if (code >= 200 && code < 300) return 'success';
    if (code >= 300 && code < 400) return 'redirect';
    if (code >= 400 && code < 500) return 'client-error';
    if (code >= 500) return 'server-error';
    return '';
}

function httpStatusText(code) {
    const map = {
        200: 'OK', 201: 'Created', 202: 'Accepted', 204: 'No Content',
        301: 'Moved Permanently', 302: 'Found', 304: 'Not Modified',
        307: 'Temporary Redirect', 308: 'Permanent Redirect',
        400: 'Bad Request', 401: 'Unauthorized', 403: 'Forbidden',
        404: 'Not Found', 405: 'Method Not Allowed', 408: 'Request Timeout',
        429: 'Too Many Requests', 500: 'Internal Server Error',
        502: 'Bad Gateway', 503: 'Service Unavailable', 504: 'Gateway Timeout'
    };
    return map[code] || '';
}

function truncateUrl(url) {
    try {
        const u = new URL(url);
        let path = u.pathname + u.search;
        return path.length > 80 ? path.substring(0, 77) + '...' : path;
    } catch {
        return url.length > 80 ? url.substring(0, 77) + '...' : url;
    }
}

function escapeHtml(text) {
    if (!text) return '';
    const div = document.createElement('div');
    div.textContent = text;
    return div.innerHTML;
}

function copyText(text) {
    navigator.clipboard.writeText(text).then(() => {
        showToast('已复制');
    }).catch(() => {
        // 退化到临时 textarea（非 HTTPS 下 clipboard API 不允许）
        const ta = document.createElement('textarea');
        ta.value = text;
        document.body.appendChild(ta);
        ta.select();
        try { document.execCommand('copy'); showToast('已复制'); } catch (e) {}
        document.body.removeChild(ta);
    });
}

// 复制 Response Body：文本体直接复制原文，媒体体复制 base64 编码。
function copyRespBody(id) {
    const item = trafficData.find(t => t.id === id);
    if (!item) return;
    const body = item.resp_body || item.resp_body_base64 || '';
    if (!body) {
        showToast('响应体为空');
        return;
    }
    copyText(body);
}

// ====== 复制菜单 ======
function toggleCopyMenu(dropId, toggleId) {
    const drop = document.getElementById(dropId);
    if (!drop) return;
    const open = drop.style.display !== 'none';
    // 先关闭页面上的所有下拉
    document.querySelectorAll('.copy-dropdown').forEach(el => el.style.display = 'none');
    if (!open) drop.style.display = 'block';
}

// 点击其他位置时收起所有复制下拉
document.addEventListener('click', (e) => {
    if (!e.target.closest('.copy-menu')) {
        document.querySelectorAll('.copy-dropdown').forEach(el => el.style.display = 'none');
    }
});

function copyMenuCopy(kind, entryId, dropId) {
    const item = trafficData.find(t => t.id === entryId);
    if (!item) return;
    document.getElementById(dropId).style.display = 'none';
    if (kind === 'url') {
        copyText(item.url || '');
        return;
    }
    if (kind === 'json') {
        // 原始 JSON：与 ws 推送原始一致（缩进便于阅读）。
        copyText(JSON.stringify(item, null, 2));
        return;
    }
    if (kind === 'text') {
        copyText(trafficEntryToText(item));
        return;
    }
}

// traffic entry 输出为带字段名的可读纯文本。
function trafficEntryToText(e) {
    const L = [];
    L.push(`# Request`);
    L.push(`Method:  ${e.method}`);
    L.push(`URL:      ${e.url}`);
    L.push(`ID:       ${e.id}`);
    L.push(`Time:     ${new Date(e.timestamp).toISOString()}`);
    L.push(`Duration: ${e.duration} ms`);
    L.push(`Hooked:   ${e.hooked}${e.mocked ? ' (Mocked)' : e.blocked ? ' (Blocked)' : ''}`);
    L.push('');
    if (e.req_headers && Object.keys(e.req_headers).length) {
        L.push('## Request Headers');
        for (const [k, v] of Object.entries(e.req_headers)) L.push(`${k}: ${v}`);
        L.push('');
    }
    if (e.req_body) {
        L.push('## Request Body');
        L.push(e.req_body);
        L.push('');
    }
    L.push('# Response');
    L.push(`Status:   ${e.status_code ?? '—'}`);
    if (e.resp_headers && Object.keys(e.resp_headers).length) {
        L.push('## Response Headers');
        for (const [k, v] of Object.entries(e.resp_headers)) L.push(`${k}: ${v}`);
        L.push('');
    }
    if (e.resp_body_base64) {
        L.push('## Response Body');
        if (e.resp_body_notice) L.push(e.resp_body_notice);
        const kind = e.resp_body_binary ? '二进制内容' : '媒体内容';
        L.push(`[${kind}，base64 长度 ${e.resp_body_base64.length} 字符]`);
    } else if (e.resp_body) {
        L.push('## Response Body');
        if (e.resp_body_notice) L.push(e.resp_body_notice);
        L.push(e.resp_body);
    } else if (e.resp_body_notice) {
        L.push('## Response Body');
        L.push(e.resp_body_notice);
    }
    return L.join('\n');
}

let toastTimer = null;
function showToast(msg) {
    let el = document.getElementById('toast');
    if (!el) {
        el = document.createElement('div');
        el.id = 'toast';
        document.body.appendChild(el);
    }
    el.textContent = msg;
    el.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.classList.remove('show'), 1600);
}

function getHeaderValue(headers, name) {
    if (!headers) return '';
    const lower = name.toLowerCase();
    for (const [k, v] of Object.entries(headers)) {
        if (k.toLowerCase() === lower) return v;
    }
    return '';
}

function mimeOfContentType(ct) {
    if (!ct) return '';
    return ct.split(';')[0].trim().toLowerCase();
}

// 媒体类型（image/audio/video）响应体：以 base64 data URI 方式渲染为可预览的媒体。
function renderMediaBody(title, base64, headers, id) {
    const ct = getHeaderValue(headers, 'Content-Type') || 'application/octet-stream';
    const mime = mimeOfContentType(ct) || 'application/octet-stream';
    const dataUri = `data:${mime};base64,${base64}`;
    const rawUrl = id ? trafficResponseBodyUrl(id) : dataUri;
    const downloadUrl = id ? trafficResponseBodyUrl(id, true) : dataUri;

    let inner = '';
    if (mime.startsWith('image/')) {
        inner = `<div class="media-image-box">
            <img class="media-preview media-image" src="${rawUrl}" alt="${escapeHtml(title)}">
            <div class="media-dim"></div>
        </div>`;
    } else if (mime.startsWith('audio/')) {
        inner = `<audio class="media-preview media-audio" controls preload="metadata" src="${rawUrl}"></audio>`;
    } else if (mime.startsWith('video/')) {
        inner = `<video class="media-preview media-video" controls preload="metadata" src="${rawUrl}"></video>`;
    } else {
        inner = `<a class="media-download" href="${downloadUrl}" download>⬇ 下载媒体文件</a>`;
    }

    const approxBytes = Math.floor(base64.length * 3 / 4);
    const meta = `<div class="media-meta">${escapeHtml(ct)} · 约 ${approxBytes} 字节 · <a href="${downloadUrl}" download>下载</a> · <a href="${rawUrl}" target="_blank" rel="noopener">新窗口打开</a></div>`;
    const copyBtn = id ? ` <button class="copy-section-btn" onclick="copyRespBody('${id}')">复制</button>` : '';

    return `<div class="detail-section"><h4>${escapeHtml(title)}${copyBtn}</h4>${inner}${meta}</div>`;
}

function renderBodyNotice(notice) {
    return `<div class="body-notice">${escapeHtml(notice)}</div>`;
}

// 非媒体二进制内容：不按文本渲染，提供明确提示与下载入口。
function trafficResponseBodyUrl(id, download) {
    const base = `${API_BASE}/api/traffic/${encodeURIComponent(id)}/response-body`;
    return download ? `${base}?download=1` : base;
}

function renderBinaryBody(title, base64, headers, id, notice) {
    const ct = getHeaderValue(headers, 'Content-Type') || 'application/octet-stream';
    const mime = mimeOfContentType(ct) || 'application/octet-stream';
    const dataUri = `data:${mime};base64,${base64}`;
    const rawUrl = id ? trafficResponseBodyUrl(id) : dataUri;
    const downloadUrl = id ? trafficResponseBodyUrl(id, true) : dataUri;
    const approxBytes = Math.floor(base64.length * 3 / 4);
    const copyBtn = id ? ` <button class="copy-section-btn" onclick="copyRespBody('${id}')">复制</button>` : '';
    return `<div class="detail-section"><h4>${escapeHtml(title)}${copyBtn}</h4>
        ${notice ? renderBodyNotice(notice) : ''}
        <div class="binary-box">
            <div class="binary-meta">二进制内容 · ${escapeHtml(ct)} · 约 ${approxBytes} 字节</div>
            <div class="binary-actions">
                <a class="media-download" href="${downloadUrl}" download>⬇ 下载</a>
                <a class="media-download" href="${rawUrl}" target="_blank" rel="noopener">新窗口打开</a>
            </div>
        </div>
    </div>`;
}

// 图片加载完成后显示真实像素尺寸；1×1 透明图给出明确提示。
function bindMediaPreview() {
    trafficDetail.querySelectorAll('.media-image').forEach(img => {
        const dimEl = img.parentElement ? img.parentElement.querySelector('.media-dim') : null;
        const update = () => {
            const w = img.naturalWidth || 0;
            const h = img.naturalHeight || 0;
            if (!dimEl) return;
            if (w && h) {
                const hint = (w === 1 && h === 1) ? '（1×1 透明/追踪像素，故肉眼不可见）' : '';
                dimEl.textContent = `尺寸：${w} × ${h} px${hint}`;
            }
        };
        if (img.complete && img.naturalWidth) {
            update();
        } else {
            img.addEventListener('load', update);
            img.addEventListener('error', () => { if (dimEl) dimEl.textContent = '图片加载失败'; });
        }
    });
}

function tryFormatJson(text) {
    try {
        const obj = JSON.parse(text);
        return escapeHtml(JSON.stringify(obj, null, 2));
    } catch {
        return escapeHtml(text);
    }
}

// ====== 流量列表 / 详情分栏宽度拖动 ======
const trafficContainer = document.getElementById('trafficContainer');
const trafficResizer = document.getElementById('trafficResizer');
const TRAFFIC_SPLIT_KEY = 'reqtap.trafficListRatio';
const TRAFFIC_SPLIT_DEFAULT = 0.54;
const TRAFFIC_SPLIT_MIN_LIST = 200;
const TRAFFIC_SPLIT_MIN_DETAIL = 240;

function clampTrafficListRatio(ratio) {
    if (!trafficContainer) return TRAFFIC_SPLIT_DEFAULT;
    const width = trafficContainer.getBoundingClientRect().width;
    if (!width) return ratio;
    const minRatio = Math.min(TRAFFIC_SPLIT_MIN_LIST / width, 0.75);
    const maxRatio = Math.max(minRatio, 1 - TRAFFIC_SPLIT_MIN_DETAIL / width);
    return Math.min(Math.max(ratio, minRatio), maxRatio);
}

function applyTrafficListRatio(ratio, persist) {
    const clamped = clampTrafficListRatio(ratio);
    if (trafficContainer) {
        trafficContainer.style.setProperty('--traffic-list-width', (clamped * 100).toFixed(2) + '%');
    }
    if (trafficResizer) {
        trafficResizer.setAttribute('aria-valuenow', String(Math.round(clamped * 100)));
    }
    if (persist) {
        try { localStorage.setItem(TRAFFIC_SPLIT_KEY, clamped.toFixed(4)); } catch (e) {}
    }
    return clamped;
}

function currentTrafficListRatio() {
    if (!trafficContainer || !trafficList) return TRAFFIC_SPLIT_DEFAULT;
    const width = trafficContainer.getBoundingClientRect().width;
    if (!width) return TRAFFIC_SPLIT_DEFAULT;
    return trafficList.getBoundingClientRect().width / width;
}

function initTrafficResizer() {
    if (!trafficContainer || !trafficResizer) return;

    let savedRatio = TRAFFIC_SPLIT_DEFAULT;
    try {
        const v = parseFloat(localStorage.getItem(TRAFFIC_SPLIT_KEY));
        if (Number.isFinite(v) && v >= 0.15 && v <= 0.85) savedRatio = v;
    } catch (e) {}
    applyTrafficListRatio(savedRatio, false);

    let dragging = false;
    const updateFromClientX = (clientX) => {
        const rect = trafficContainer.getBoundingClientRect();
        if (!rect.width) return;
        applyTrafficListRatio((clientX - rect.left) / rect.width, false);
    };

    trafficResizer.addEventListener('pointerdown', (e) => {
        if (e.button !== undefined && e.button !== 0) return;
        dragging = true;
        trafficResizer.classList.add('dragging');
        document.body.classList.add('traffic-resizing');
        if (trafficResizer.setPointerCapture) {
            try { trafficResizer.setPointerCapture(e.pointerId); } catch (err) {}
        }
        updateFromClientX(e.clientX);
        e.preventDefault();
    });
    trafficResizer.addEventListener('pointermove', (e) => {
        if (dragging) updateFromClientX(e.clientX);
    });
    const endDrag = (e) => {
        if (!dragging) return;
        dragging = false;
        trafficResizer.classList.remove('dragging');
        document.body.classList.remove('traffic-resizing');
        if (e && e.pointerId !== undefined && trafficResizer.releasePointerCapture) {
            try { trafficResizer.releasePointerCapture(e.pointerId); } catch (err) {}
        }
        applyTrafficListRatio(currentTrafficListRatio(), true);
    };
    trafficResizer.addEventListener('pointerup', endDrag);
    trafficResizer.addEventListener('pointercancel', endDrag);

    trafficResizer.addEventListener('keydown', (e) => {
        if (e.key !== 'ArrowLeft' && e.key !== 'ArrowRight') return;
        e.preventDefault();
        const width = trafficContainer.getBoundingClientRect().width || 1;
        const stepPx = e.shiftKey ? 48 : 16;
        const delta = e.key === 'ArrowLeft' ? -stepPx : stepPx;
        applyTrafficListRatio(currentTrafficListRatio() + delta / width, true);
    });
    trafficResizer.addEventListener('dblclick', () => {
        applyTrafficListRatio(TRAFFIC_SPLIT_DEFAULT, true);
    });

    window.addEventListener('resize', () => {
        applyTrafficListRatio(currentTrafficListRatio(), false);
    });
}

initTrafficResizer();

// Init
loadTraffic();
loadLogging();
// 实时推送默认不启用，需手动点“实时推送”可视化开启。
document.getElementById('statusDot').className = 'status-dot offline';
document.getElementById('statusText').textContent = '推送已关闭';

// Refresh rules when tab changes
const observer = new MutationObserver(() => {
    if (currentTab === 'rules') loadRules();
});
document.querySelectorAll('.tab-content').forEach(el => {
    observer.observe(el, { attributes: true, attributeFilter: ['class'] });
});
