(function () {
  'use strict';
  var app = document.getElementById('app');
  if (!app) return;
  var trackLink = document.getElementById('trackLink');
  if (trackLink && new URLSearchParams(location.search).get('site')) trackLink.href = '/track/?site=' + encodeURIComponent(new URLSearchParams(location.search).get('site'));
  var originalFetch = window.fetch.bind(window);
  window.fetch = function (input, init) {
    var url = typeof input === 'string' ? input : input.url;
    var opts = init || {};
    return originalFetch(input, opts).then(function (response) {
      if (/\/api\/family\/settings$/.test(url)) response.clone().json().then(function (result) {
        if (!result.screenKey) return;
        var target = document.getElementById('screenKeyOutput');
        if (!target) return;
        var link = new URL('/display/', location.origin);
        link.searchParams.set('site', new URLSearchParams(location.search).get('site') || 'main');
        link.searchParams.set('family', result.screenKey);
        target.textContent = 'Copy this new screen link now; it is shown only once: ' + link.href;
      }).catch(function () {});
      return response;
    });
  };
  var observer = new MutationObserver(function () {
    var checkbox = document.getElementById('showHome');
    var settings = checkbox && checkbox.closest('.card');
    if (!settings || settings.dataset.keyControls) return;
    if (!checkbox || !settings.querySelector('#saveSettings')) return;
    settings.dataset.keyControls = '1';
    var controls = document.createElement('div');
    var rotate = document.createElement('button'); rotate.type = 'button'; rotate.textContent = 'Create or replace screen link';
    var output = document.createElement('p'); output.id = 'screenKeyOutput'; output.setAttribute('role', 'status');
    controls.appendChild(rotate); controls.appendChild(output); settings.appendChild(controls);
    checkbox.addEventListener('change', function () { if (!checkbox.checked) output.textContent = ''; });
    rotate.onclick = function () {
      checkbox.checked = true;
      var showScore = settings.querySelector('#showScore');
      fetch('/api/family/settings', { method: 'PUT', headers: { 'Content-Type': 'application/json', 'X-Salah-Screen': '1' }, credentials: 'same-origin', body: JSON.stringify({ showScore: !!(showScore && showScore.checked), showHome: true, newScreenKey: true }) })
        .then(function (r) { return r.json().then(function (j) { if (!r.ok) throw Error(j.error || 'Could not create screen link'); return j; }); })
        .then(function (j) { var url = new URL('/display/', location.origin); url.searchParams.set('site', new URLSearchParams(location.search).get('site') || 'main'); url.searchParams.set('family', j.screenKey); output.textContent = 'Copy this link now. It will only be shown once: ' + url.href; })
        .catch(function (e) { output.textContent = e.message; });
    };
  });
  observer.observe(app, { childList: true, subtree: true });
}());
