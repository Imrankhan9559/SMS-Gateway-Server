(() => {
  'use strict';

  const apiPath = document.body.dataset.apiPath || '/api';
  const apiBase = new URL(apiPath, window.location.origin).toString().replace(/\/+$/, '');

  const form = document.getElementById('login-form');
  const identifierInput = document.getElementById('identifier');
  const codeInput = document.getElementById('code');
  const errorBox = document.getElementById('login-error');
  const submitButton = document.getElementById('login-submit');

  function showError(message) {
    errorBox.textContent = message;
    errorBox.hidden = false;
  }

  function clearError() {
    errorBox.textContent = '';
    errorBox.hidden = true;
  }

  async function checkExistingSession() {
    try {
      const response = await fetch(apiBase + '/web/v1/auth/session', {
        method: 'GET',
        credentials: 'same-origin',
        headers: { Accept: 'application/json' }
      });
      if (response.ok) {
        window.location.replace('/dashboard');
      }
    } catch (_) {
      // The login form remains usable if the session probe fails.
    }
  }

  form.addEventListener('submit', async (event) => {
    event.preventDefault();
    clearError();

    const identifier = identifierInput.value.trim();
    const code = codeInput.value.trim();

    if (!identifier || !code) {
      showError('Enter your phone number or Login ID and the one-time Login Code from the Android app.');
      return;
    }

    submitButton.disabled = true;
    submitButton.textContent = 'Signing in…';

    try {
      const response = await fetch(apiBase + '/web/v1/auth/login', {
        method: 'POST',
        credentials: 'same-origin',
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json'
        },
        body: JSON.stringify({ identifier, code })
      });

      let data = null;
      try {
        data = await response.json();
      } catch (_) {
        data = null;
      }

      if (!response.ok) {
        showError((data && data.error) || 'Could not sign in. Please try again.');
        return;
      }

      window.location.replace('/dashboard');
    } catch (_) {
      showError('Could not reach the server. Check your connection and try again.');
    } finally {
      submitButton.disabled = false;
      submitButton.textContent = 'Open dashboard';
    }
  });

  checkExistingSession();
})();
