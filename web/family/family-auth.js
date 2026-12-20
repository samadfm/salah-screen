'use strict';
(function () {
  var signup = false;
  function $(id) { return document.getElementById(id); }
  if (!$('auth')) return;
  function mode(value) {
    signup = value;
    $('guardianRow').hidden = !value;
    $('repeatRow').hidden = !value;
    $('password2').required = value;
    $('password').autocomplete = value ? 'new-password' : 'current-password';
    $('authButton').textContent = value ? 'Create account' : 'Log in';
    $('authMode').hidden = value;
    $('modeLink').hidden = !value;
    $('signupTab').hidden = value || !$('signupTab').dataset.enabled;
  }
  $('loginTab').onclick = function (event) { event.preventDefault(); mode(false); };
  $('signupTab').onclick = function (event) { event.preventDefault(); mode(true); };
  $('auth').onsubmit = function (event) {
    event.preventDefault();
    $('error').textContent = '';
    if (signup && $('password').value !== $('password2').value) { $('error').textContent = 'Passwords do not match.'; return; }
    var body = { email: $('email').value, password: $('password').value, site: new URLSearchParams(location.search).get('site') || 'main' };
    if (signup) body.guardian = $('guardian').checked;
    fetch('/api/family/' + (signup ? 'signup-account' : 'login'), { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Salah-Screen': '1' }, body: JSON.stringify(body) })
      .then(function (response) { return response.json().catch(function () { return {}; }).then(function (data) { if (!response.ok) throw Error(data.error || 'Could not complete that request'); return data; }); })
      .then(function () { location.reload(); })
      .catch(function (error) { $('error').textContent = error.message; });
  };
  fetch('/api/security/family-accounts').then(function (response) { return response.json(); }).then(function (data) {
    if (data.enabled) {
      fetch('/api/family/signup').then(function (response) { return response.json(); }).then(function (signupData) {
        $('signupTab').dataset.enabled = signupData.enabled ? '1' : '';
        $('signupTab').hidden = !signupData.enabled;
        $('signupUnavailable').hidden = !!signupData.enabled;
      }).catch(function () { $('signupUnavailable').hidden = false; });
      return;
    }
    var app = $('app'); app.textContent = '';
    var card = document.createElement('section'); card.className = 'card';
    var heading = document.createElement('h1'); heading.textContent = 'Family tracking'; card.appendChild(heading);
    var note = document.createElement('p'); note.textContent = 'Family tracking is managed in the admin console.'; card.appendChild(note);
    var link = document.createElement('a'); link.href = '/admin/'; link.textContent = 'Open admin console'; card.appendChild(link);
    app.appendChild(card);
  }).catch(function () { });
  mode(false);
})();
