(() => {
  'use strict';

  const apiPath = document.body.dataset.apiPath || '/api';
  const apiBase = new URL(apiPath, window.location.origin).toString().replace(/\/+$/, '');
  const pageLimit = 50;

  const state = {
    csrfToken: '',
    server: null,
    credentials: null,
    devices: [],
    tab: 'sent',
    items: [],
    total: 0,
    offset: 0,
    loadingHistory: false,
    historyRequestId: 0
  };

  const elements = {
    alert: document.getElementById('dashboard-alert'),
    loginId: document.getElementById('session-login-id'),
    refreshAll: document.getElementById('refresh-all-button'),
    logout: document.getElementById('logout-button'),
    credentialsList: document.getElementById('credentials-list'),
    guideDownload: document.getElementById('guide-download-link'),
    apiDocs: document.getElementById('api-docs-link'),
    deviceList: document.getElementById('device-list'),
    deviceBadge: document.getElementById('device-count-badge'),
    deviceSelect: document.getElementById('device-select'),
    pingUrl: document.getElementById('ping-url'),
    copyPing: document.getElementById('copy-ping-button'),
    uptimeLink: document.getElementById('uptime-link'),
    testPing: document.getElementById('test-ping-button'),
    pingStatus: document.getElementById('ping-status'),
    sendForm: document.getElementById('send-form'),
    recipients: document.getElementById('recipients'),
    messageText: document.getElementById('message-text'),
    simSelect: document.getElementById('sim-select'),
    deliveryReport: document.getElementById('delivery-report'),
    sendSubmit: document.getElementById('send-submit'),
    sendStatus: document.getElementById('send-status'),
    tabs: Array.from(document.querySelectorAll('.tab')),
    historyRefresh: document.getElementById('history-refresh'),
    historySummary: document.getElementById('history-summary'),
    historyList: document.getElementById('history-list'),
    loadMore: document.getElementById('load-more-button'),
    toast: document.getElementById('toast')
  };

  let toastTimer = null;

  function createElement(tag, className, text) {
    const element = document.createElement(tag);
    if (className) element.className = className;
    if (text !== undefined && text !== null) element.textContent = String(text);
    return element;
  }

  function showBanner(message) {
    elements.alert.textContent = message;
    elements.alert.hidden = false;
  }

  function hideBanner() {
    elements.alert.textContent = '';
    elements.alert.hidden = true;
  }

  function showToast(message, isError = false) {
    elements.toast.textContent = message;
    elements.toast.classList.toggle('error', isError);
    elements.toast.classList.add('show');
    window.clearTimeout(toastTimer);
    toastTimer = window.setTimeout(() => elements.toast.classList.remove('show'), 2400);
  }

  function formatDate(value) {
    if (!value) return '—';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return String(value);
    return date.toLocaleString(undefined, {
      year: 'numeric',
      month: 'short',
      day: 'numeric',
      hour: '2-digit',
      minute: '2-digit'
    });
  }

  function timeAgo(value) {
    if (!value) return 'never';
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return String(value);
    const seconds = Math.max(0, Math.floor((Date.now() - date.getTime()) / 1000));
    if (seconds < 45) return 'just now';
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) return minutes + ' min ago';
    const hours = Math.floor(minutes / 60);
    if (hours < 24) return hours + ' hr ago';
    const days = Math.floor(hours / 24);
    return days + ' day' + (days === 1 ? '' : 's') + ' ago';
  }

  async function apiRequest(path, options = {}) {
    const method = (options.method || 'GET').toUpperCase();
    const headers = { Accept: 'application/json' };
    let body;

    if (options.body !== undefined) {
      headers['Content-Type'] = 'application/json';
      body = JSON.stringify(options.body);
    }

    if (method !== 'GET' && method !== 'HEAD' && state.csrfToken) {
      headers['X-CSRF-Token'] = state.csrfToken;
    }

    let response;
    try {
      response = await fetch(apiBase + path, {
        method,
        credentials: 'same-origin',
        headers,
        body,
        cache: 'no-store'
      });
    } catch (_) {
      throw new Error('Could not reach the server. Check your connection and try again.');
    }

    let data = null;
    try {
      data = await response.json();
    } catch (_) {
      data = null;
    }

    if (response.status === 401) {
      window.location.replace('/login');
      const error = new Error('Your session has expired. Please sign in again.');
      error.status = 401;
      throw error;
    }

    if (!response.ok) {
      const error = new Error((data && data.error) || 'Request failed (' + response.status + ').');
      error.status = response.status;
      throw error;
    }

    return data;
  }

  function fallbackCopy(text) {
    const area = document.createElement('textarea');
    area.value = text;
    area.setAttribute('readonly', '');
    area.style.position = 'fixed';
    area.style.opacity = '0';
    document.body.appendChild(area);
    area.select();
    const copied = document.execCommand('copy');
    area.remove();
    if (!copied) {
      throw new Error('Copy command was rejected.');
    }
  }

  async function copyText(text, button) {
    try {
      if (navigator.clipboard && window.isSecureContext) {
        await navigator.clipboard.writeText(text);
      } else {
        fallbackCopy(text);
      }

      if (button) {
        const original = button.textContent;
        button.textContent = 'Copied';
        window.setTimeout(() => {
          button.textContent = original;
        }, 1300);
      }
      showToast('Copied to clipboard');
    } catch (_) {
      showToast('Could not copy automatically. Select the text and copy it manually.', true);
    }
  }

  function createCredentialRow(label, value, options = {}) {
    const row = createElement('div', 'credential-row');
    const labelRow = createElement('div', 'credential-label');
    labelRow.appendChild(createElement('span', '', label));
    row.appendChild(labelRow);

    const valueRow = createElement('div', 'credential-value');
    const code = createElement('code', options.masked ? 'masked' : '', options.masked ? '••••••••••••' : value);
    code.title = options.masked ? 'Hidden secret — use Copy to copy it' : value;
    valueRow.appendChild(code);

    if (options.masked) {
      let visible = false;
      const toggle = createElement('button', 'btn btn-sm', 'Show');
      toggle.type = 'button';
      toggle.setAttribute('aria-label', 'Show or hide ' + label);
      toggle.addEventListener('click', () => {
        visible = !visible;
        code.textContent = visible ? value : '••••••••••••';
        code.classList.toggle('masked', !visible);
        toggle.textContent = visible ? 'Hide' : 'Show';
      });
      valueRow.appendChild(toggle);
    }

    const copyButton = createElement('button', 'btn btn-sm', 'Copy');
    copyButton.type = 'button';
    copyButton.setAttribute('aria-label', 'Copy ' + label);
    copyButton.addEventListener('click', () => copyText(value, copyButton));
    valueRow.appendChild(copyButton);

    row.appendChild(valueRow);
    return row;
  }

  function renderCredentials(credentials, server, webhook) {
    state.credentials = credentials;
    state.server = server;
    elements.credentialsList.replaceChildren();

    elements.credentialsList.appendChild(createCredentialRow('Login ID', credentials.loginId));
    elements.credentialsList.appendChild(createCredentialRow('API password', credentials.password, { masked: true }));
    elements.credentialsList.appendChild(createCredentialRow('API base URL (for other apps)', credentials.apiBaseUrl));
    if (webhook && webhook.url) {
      elements.credentialsList.appendChild(createCredentialRow('Incoming SMS webhook (auto-configured)', webhook.url));
    }

    elements.guideDownload.href = apiBase + '/web/v1/guide';
    if (credentials.apiDocsUrl) {
      elements.apiDocs.hidden = false;
      elements.apiDocs.href = apiBase + '/docs';
    } else {
      elements.apiDocs.hidden = true;
    }

    elements.pingUrl.textContent = server.pingUrl;
    elements.uptimeLink.href = server.uptimeRobotUrl || 'https://uptimerobot.com/dashboard#addMonitor';
  }

  function renderDevices(devices) {
    state.devices = devices || [];
    const list = state.devices;
    const onlineCount = list.filter((device) => device.online).length;

    elements.deviceBadge.classList.remove('online', 'offline');
    if (list.length === 0) {
      elements.deviceBadge.textContent = 'No devices';
      elements.deviceBadge.classList.add('offline');
    } else {
      elements.deviceBadge.textContent = onlineCount + ' of ' + list.length + ' online';
      elements.deviceBadge.classList.add(onlineCount > 0 ? 'online' : 'offline');
    }

    elements.deviceList.replaceChildren();
    if (list.length === 0) {
      elements.deviceList.appendChild(createElement(
        'div',
        'empty-state',
        'No Android device is connected yet. Open SMS Gateway on the phone, sign in with your Login ID, and turn the gateway on.'
      ));
    } else {
      list.forEach((device) => {
        const item = createElement('div', 'device-item');
        const top = createElement('div', 'device-top');
        top.appendChild(createElement('span', 'device-name', device.name || 'Android device'));

        const pill = createElement('span', 'status-pill ' + (device.online ? 'online' : 'offline'), device.online ? 'Online' : 'Last seen ' + timeAgo(device.lastSeen));
        top.appendChild(pill);
        item.appendChild(top);

        item.appendChild(createElement(
          'div',
          'device-meta',
          'Device ID: ' + device.id + ' · Last contact: ' + formatDate(device.lastSeen)
        ));

        const simRow = createElement('div', 'sim-row');
        const sims = device.simCards || [];
        if (sims.length === 0) {
          simRow.appendChild(createElement('span', 'sim-chip', 'No SIM details uploaded yet'));
        } else {
          sims.forEach((sim) => {
            const parts = ['SIM ' + sim.simNumber];
            if (sim.phoneNumber) parts.push(sim.phoneNumber);
            if (sim.carrierName) parts.push(sim.carrierName);
            simRow.appendChild(createElement('span', 'sim-chip', parts.join(' · ')));
          });
        }
        item.appendChild(simRow);
        elements.deviceList.appendChild(item);
      });
    }

    const previousSelection = elements.deviceSelect.value;
    elements.deviceSelect.replaceChildren();
    const autoOption = createElement('option', '', 'Auto — most recently active');
    autoOption.value = '';
    elements.deviceSelect.appendChild(autoOption);

    list.forEach((device) => {
      const option = createElement('option', '', (device.name || 'Android device') + ' — ' + device.id);
      option.value = device.id;
      elements.deviceSelect.appendChild(option);
    });

    if (previousSelection && list.some((device) => device.id === previousSelection)) {
      elements.deviceSelect.value = previousSelection;
    } else {
      elements.deviceSelect.value = '';
    }

    updateSendButtonState();
  }

  function updateSendButtonState() {
    const hasDevices = state.devices.length > 0;
    elements.sendSubmit.disabled = !hasDevices || elements.sendSubmit.dataset.busy === '1';
    if (!hasDevices) {
      elements.sendSubmit.title = 'Connect an Android device first';
    } else {
      elements.sendSubmit.title = '';
    }
  }

  async function loadMe(options = {}) {
    const shouldRenderCredentials = options.renderCredentials !== false;
    const me = await apiRequest('/web/v1/me');
    state.server = me.server;
    state.credentials = me.credentials;
    elements.loginId.textContent = me.loginId;

    if (shouldRenderCredentials) {
      renderCredentials(me.credentials, me.server, me.webhook);
    } else {
      elements.pingUrl.textContent = me.server.pingUrl;
      elements.uptimeLink.href = me.server.uptimeRobotUrl || 'https://uptimerobot.com/dashboard#addMonitor';
    }

    renderDevices(me.devices || []);
  }

  function showSendStatus(message, isError) {
    elements.sendStatus.textContent = message;
    elements.sendStatus.classList.toggle('success', !isError);
    elements.sendStatus.hidden = false;
  }

  function hideSendStatus() {
    elements.sendStatus.textContent = '';
    elements.sendStatus.hidden = true;
    elements.sendStatus.classList.remove('success');
  }

  async function sendMessage(event) {
    event.preventDefault();
    hideSendStatus();

    const rawRecipients = elements.recipients.value.trim();
    const text = elements.messageText.value.trim();

    const recipients = Array.from(new Set(
      rawRecipients.split(/[\s,;]+/).map((value) => value.trim()).filter(Boolean)
    ));

    if (recipients.length === 0) {
      showSendStatus('Add at least one recipient phone number.', true);
      return;
    }
    if (!text) {
      showSendStatus('Type a message before sending.', true);
      return;
    }
    if (state.devices.length === 0) {
      showSendStatus('Connect an Android device before sending an SMS.', true);
      return;
    }

    const payload = {
      phoneNumbers: recipients,
      text,
      withDeliveryReport: elements.deliveryReport.checked
    };
    if (elements.deviceSelect.value) payload.deviceId = elements.deviceSelect.value;
    if (elements.simSelect.value) payload.simNumber = Number(elements.simSelect.value);

    elements.sendSubmit.dataset.busy = '1';
    elements.sendSubmit.disabled = true;
    elements.sendSubmit.textContent = 'Queueing…';

    try {
      const result = await apiRequest('/web/v1/messages', { method: 'POST', body: payload });
      showSendStatus('Queued message ' + result.message.id + '. It will be sent as soon as the Android phone picks it up.', false);
      elements.messageText.value = '';
      if (state.tab !== 'sent') {
        switchTab('sent', false);
      }
      await loadHistory({ reset: true, silent: true });
      showToast('Message queued');
    } catch (error) {
      showSendStatus(error.message || 'Could not queue the message. Please try again.', true);
    } finally {
      delete elements.sendSubmit.dataset.busy;
      elements.sendSubmit.textContent = 'Queue SMS';
      updateSendButtonState();
    }
  }

  function messageTextElement(item) {
    const placeholder = ['hashed', 'encrypted', 'data'].includes(item.contentType);
    const className = 'message-text' + (placeholder ? ' placeholder' : '');
    let text = item.text || '';
    if (!text) {
      text = item.contentType === 'encrypted'
        ? 'Encrypted message'
        : item.contentType === 'hashed'
          ? 'Original text unavailable for this previously hashed message.'
          : 'Empty message';
    }
    return createElement('p', className, text);
  }

  function renderHistory() {
    const isSent = state.tab === 'sent';
    elements.historySummary.textContent =
      state.total + ' ' + (isSent ? 'sent' : 'received') + ' message' + (state.total === 1 ? '' : 's') +
      ' · showing ' + state.items.length;

    elements.historyList.replaceChildren();
    if (state.items.length === 0) {
      elements.historyList.appendChild(createElement(
        'div',
        'empty-state',
        isSent
          ? 'No sent messages yet. Use the form above or the API to queue one.'
          : 'No received messages yet. Once the Android phone is connected and its webhook syncs, incoming SMS will appear here.'
      ));
    } else {
      state.items.forEach((item) => {
        const row = createElement('article', 'message-item');
        const main = createElement('div', 'message-main');
        main.appendChild(messageTextElement(item));

        const meta = createElement('div', 'message-meta');
        if (isSent) {
          meta.appendChild(createElement('span', '', 'To: ' + ((item.phoneNumbers || []).join(', ') || '—')));
          meta.appendChild(createElement('span', '', 'Created: ' + formatDate(item.createdAt)));
          if (item.deviceId) meta.appendChild(createElement('span', '', 'Device: ' + item.deviceId));
          if (item.simNumber) meta.appendChild(createElement('span', '', 'SIM ' + item.simNumber));
        } else {
          meta.appendChild(createElement('span', '', 'From: ' + (item.sender || 'Unknown sender')));
          if (item.recipient) meta.appendChild(createElement('span', '', 'To SIM: ' + item.recipient));
          meta.appendChild(createElement('span', '', 'Received: ' + formatDate(item.receivedAt)));
          if (item.deviceId) meta.appendChild(createElement('span', '', 'Device: ' + item.deviceId));
          if (item.simNumber) meta.appendChild(createElement('span', '', 'SIM ' + item.simNumber));
        }
        main.appendChild(meta);

        const right = createElement('div', 'message-right');
        if (isSent) {
          const stateValue = String(item.state || 'Pending');
          right.appendChild(createElement(
            'span',
            'state-badge ' + stateValue.toLowerCase(),
            stateValue
          ));
          right.appendChild(createElement('span', 'small muted', timeAgo(item.createdAt)));
          const errors = (item.recipients || []).filter((recipient) => recipient.error);
          if (errors.length > 0) {
            const errorBox = createElement('div', 'recipient-errors');
            errors.forEach((recipient) => {
              errorBox.appendChild(createElement(
                'div',
                '',
                recipient.phoneNumber + ': ' + recipient.error
              ));
            });
            right.appendChild(errorBox);
          }
        } else {
          right.appendChild(createElement('span', 'state-badge received', 'Received'));
          right.appendChild(createElement('span', 'small muted', timeAgo(item.receivedAt)));
        }

        row.appendChild(main);
        row.appendChild(right);
        elements.historyList.appendChild(row);
      });
    }

    const hasMore = state.items.length < state.total;
    elements.loadMore.hidden = !hasMore;
    if (hasMore) {
      elements.loadMore.textContent = 'Load more (' + (state.total - state.items.length) + ' remaining)';
    }
  }

  async function loadHistory(options = {}) {
    const reset = options.reset === true;
    const silent = options.silent === true;

    if (reset) {
      state.offset = 0;
    }

    if (!silent) {
      elements.historySummary.textContent = 'Loading history…';
    }

    const requestId = ++state.historyRequestId;
    state.loadingHistory = true;

    try {
      const data = await apiRequest(
        '/web/v1/messages/' + state.tab + '?limit=' + pageLimit + '&offset=' + state.offset
      );

      if (requestId !== state.historyRequestId) {
        return;
      }

      const incoming = data.items || [];
      state.items = reset ? incoming : state.items.concat(incoming);
      state.total = data.total || 0;
      state.offset = state.items.length;
      renderHistory();
    } catch (error) {
      if (requestId === state.historyRequestId) {
        elements.historySummary.textContent = 'Could not load history.';
      }
      throw error;
    } finally {
      if (requestId === state.historyRequestId) {
        state.loadingHistory = false;
      }
    }
  }

  async function refreshAll(silent = false) {
    if (!silent) hideBanner();

    try {
      await Promise.all([
        loadMe({ renderCredentials: true }),
        loadHistory({ reset: true, silent })
      ]);
    } catch (error) {
      if (error.status === 401) return;
      if (!silent) {
        showBanner(error.message || 'Could not refresh the dashboard. Please try again.');
      }
    }
  }

  function switchTab(tab, shouldLoad = true) {
    if (tab !== 'sent' && tab !== 'received') return;
    state.tab = tab;
    elements.tabs.forEach((button) => {
      const active = button.dataset.tab === tab;
      button.classList.toggle('active', active);
      button.setAttribute('aria-selected', active ? 'true' : 'false');
    });
    state.items = [];
    state.total = 0;
    state.offset = 0;
    if (shouldLoad) {
      loadHistory({ reset: true }).catch((error) => {
        if (error.status !== 401) showBanner(error.message || 'Could not load message history.');
      });
    } else {
      renderHistory();
    }
  }

  async function logout() {
    try {
      await apiRequest('/web/v1/auth/logout', { method: 'POST' });
      window.location.replace('/login');
    } catch (error) {
      if (error.status !== 401) {
        showToast(error.message || 'Could not log out. Please try again.', true);
      }
    }
  }

  async function testPing() {
    elements.testPing.disabled = true;
    elements.pingStatus.textContent = 'Checking server and database…';
    try {
      const response = await fetch(apiBase + '/webhooks/v1/keepalive', {
        method: 'GET',
        credentials: 'same-origin',
        cache: 'no-store',
        headers: { Accept: 'application/json' }
      });
      let data = null;
      try {
        data = await response.json();
      } catch (_) {
        data = null;
      }
      if (!response.ok) {
        throw new Error((data && data.error) || 'Keepalive endpoint returned HTTP ' + response.status + '.');
      }
      elements.pingStatus.textContent = 'OK — server and database responded at ' + formatDate(data && data.time) + '.';
      showToast('Keepalive OK');
    } catch (error) {
      elements.pingStatus.textContent = error.message || 'Keepalive check failed.';
      showToast('Keepalive failed', true);
    } finally {
      elements.testPing.disabled = false;
    }
  }

  function bindEvents() {
    elements.sendForm.addEventListener('submit', sendMessage);
    elements.logout.addEventListener('click', logout);
    elements.refreshAll.addEventListener('click', () => refreshAll(false));
    elements.historyRefresh.addEventListener('click', () => {
      loadHistory({ reset: true }).catch((error) => {
        if (error.status !== 401) showBanner(error.message || 'Could not refresh history.');
      });
    });
    elements.loadMore.addEventListener('click', () => {
      if (state.loadingHistory) return;
      loadHistory({ reset: false }).catch((error) => {
        if (error.status !== 401) showBanner(error.message || 'Could not load more messages.');
      });
    });
    elements.tabs.forEach((button) => {
      button.addEventListener('click', () => switchTab(button.dataset.tab));
    });
    elements.copyPing.addEventListener('click', () => {
      const server = state.server;
      if (server) copyText(server.pingUrl, elements.copyPing);
    });
    elements.testPing.addEventListener('click', testPing);
  }

  async function init() {
    bindEvents();
    try {
      const session = await apiRequest('/web/v1/auth/session');
      state.csrfToken = session.csrfToken || '';
      elements.loginId.textContent = session.loginId || '…';
      await refreshAll(false);
    } catch (error) {
      if (error.status !== 401) {
        showBanner(error.message || 'Could not load the dashboard. Please refresh and try again.');
      }
      return;
    }

    window.setInterval(() => {
      if (document.visibilityState !== 'visible') return;
      if (state.items.length <= pageLimit) {
        loadHistory({ reset: true, silent: true }).catch(() => {});
      }
    }, 20000);

    window.setInterval(() => {
      if (document.visibilityState !== 'visible') return;
      loadMe({ renderCredentials: false }).catch(() => {});
    }, 60000);
  }

  init();
})();
