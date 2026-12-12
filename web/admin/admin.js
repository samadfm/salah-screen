/* Salah Screen admin console. SPDX-License-Identifier: AGPL-3.0-or-later */
(function () {
  'use strict';
  var M = window.SalahScreen, cfg = M.withDefaults(null), serverMode = false, serverVersion = '';
  function $(id) { return document.getElementById(id); }
  function api(method, url, body) {
    return fetch('../api/' + url, {
      method: method, headers: { 'X-Salah-Screen': '1', 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body)
    }).then(function (r) { return r.json().catch(function () { return {}; }).then(function (j) { if (!r.ok) throw new Error(j.error || ('Error ' + r.status)); return j; }); });
  }
  function getPath(o, p) { return p.split('.').reduce(function (a, k) { return a == null ? a : a[k]; }, o); }
  function setPath(o, p, v) { var ks = p.split('.'), last = ks.pop(); ks.forEach(function (k) { if (k === '__proto__' || k === 'constructor' || k === 'prototype') return; if (typeof o[k] !== 'object' || !o[k]) o[k] = {}; o = o[k]; }); if (last !== '__proto__' && last !== 'constructor' && last !== 'prototype') o[last] = v; }
  function msg(t, bad) { var m = $('saveMsg'); m.textContent = t; m.className = bad ? 'err' : 'ok'; }

  /* ---------- start: server or this browser only ---------- */
  fetch('../api/status', { cache: 'no-store' }).then(function (r) { if (!r.ok) throw 0; return r.json(); }).then(function (s) {
    serverMode = true; serverVersion = s.version || ''; $('ver').textContent = serverVersion;
    if (s.needSetup) showAuth('setup'); else if (!s.loggedIn) showAuth('login'); else start();
  }).catch(function () {
    serverMode = false;
    var b = $('banner'); b.hidden = false;
    b.textContent = 'Browser only mode: settings are saved in this browser and used by the display on this same device. To manage screens from your phone, run the Salah Screen server.';
    $('pwSection').hidden = true;
    start();
  });

  // Tell the logged in admin when a newer release exists. Linux, Raspberry Pi and Windows installs update themselves daily.
  var updateChecked = false;
  function checkUpdate(cur) {
    if (updateChecked || !/^v\d/.test(cur)) return;
    updateChecked = true;
    fetch('https://api.github.com/repos/samadfm/salah-screen/releases/latest').then(function (r) { return r.json(); }).then(function (j) {
      if (!j.tag_name || j.tag_name === cur) return;
      var b = $('banner'); b.hidden = false;
      b.textContent = 'Version ' + j.tag_name + ' is available (you have ' + cur + '). Raspberry Pi, Linux and Windows installs update themselves within a day. Docker: run docker pull ghcr.io/samadfm/salah-screen and restart the container.';
    }).catch(function () { });
  }

  function showAuth(kind) {
    $('authView').hidden = false; $('appView').hidden = true;
    var setup = kind === 'setup';
    $('authTitle').textContent = setup ? 'Create the admin password' : 'Log in';
    $('authHelp').textContent = setup ? 'Enter the 12 digit setup code shown in the server log (also in data/setup-code.txt), then choose a password of 10 or more characters.' : '';
    $('codeRow').hidden = !setup; $('pw2Row').hidden = !setup;
    $('pw').autocomplete = setup ? 'new-password' : 'current-password';
    $('authBtn').textContent = setup ? 'Create password' : 'Log in';
    $('authForm').onsubmit = function (e) {
      e.preventDefault(); $('authErr').textContent = '';
      var p;
      if (setup) {
        if ($('pw').value !== $('pw2').value) { $('authErr').textContent = 'The passwords do not match'; return; }
        p = api('POST', 'setup', { setupCode: $('setupCode').value, newPassword: $('pw').value });
      } else p = api('POST', 'login', { password: $('pw').value });
      p.then(function () { $('authView').hidden = true; start(); }).catch(function (er) { $('authErr').textContent = er.message; });
    };
  }

  function start() {
    $('appView').hidden = false;
    $('logoutBtn').hidden = !serverMode;
    if (serverMode) checkUpdate(serverVersion);
    var load = serverMode ? fetch('../api/config', { cache: 'no-store' }).then(function (r) { return r.json(); }) : Promise.resolve(M.readLocal());
    load.then(function (j) { cfg = M.withDefaults(j); buildDynamic(); fill(); renderSlides(); preview(); });
  }

  /* ---------- tabs ---------- */
  $('tabs').addEventListener('click', function (e) {
    var t = e.target.dataset.tab; if (!t) return;
    Array.prototype.forEach.call(document.querySelectorAll('#tabs button'), function (b) { b.classList.toggle('on', b.dataset.tab === t); });
    Array.prototype.forEach.call(document.querySelectorAll('section.tab'), function (s) { s.hidden = s.dataset.tab !== t; });
    if (t === 'times') { read(); preview(); }
  });

  /* ---------- generated fields ---------- */
  function buildDynamic() {
    var adj = $('adjustGrid'), names = $('namesGrid'), iq = $('iqamahGrid');
    adj.textContent = ''; names.textContent = ''; iq.textContent = '';
    M.PRAYERS.forEach(function (k) {
      adj.insertAdjacentHTML('beforeend', '<label>' + k + ' <input type="number" min="-60" max="60" data-path="calc.adjust.' + k + '"></label>');
    });
    M.PRAYERS.concat(['jumuah']).forEach(function (k) {
      names.insertAdjacentHTML('beforeend', '<label>' + k + ' <input maxlength="30" data-path="display.names.' + k + '"></label>');
    });
    M.SALAH.forEach(function (k) {
      iq.insertAdjacentHTML('beforeend', '<div class="iq-row"><b>' + k + '</b><select data-path="iqamah.' + k + '.type"><option value="offset">minutes after Adhan</option><option value="fixed">fixed time</option></select><input data-path="iqamah.' + k + '.value" placeholder="15 or 13:30"></div>');
    });
    var tz = $('tzList');
    if (!tz.children.length && Intl.supportedValuesOf) Intl.supportedValuesOf('timeZone').forEach(function (z) { var o = document.createElement('option'); o.value = z; tz.appendChild(o); });
  }

  function fields() { return document.querySelectorAll('#appView [data-path]'); }
  function fill() {
    Array.prototype.forEach.call(fields(), function (f) {
      var v = getPath(cfg, f.dataset.path);
      if (f.type === 'checkbox') f.checked = !!v; else f.value = v == null ? '' : v;
    });
    $('jumuahTimes').value = (Array.isArray(cfg.iqamah.jumuah) ? cfg.iqamah.jumuah : []).join(', ');
    showLogo(); showAdhan();
    setTimeout(function () { scaleLive(); sendLive(); }, 60);
  }
  function read() {
    Array.prototype.forEach.call(fields(), function (f) {
      var v = f.type === 'checkbox' ? f.checked : f.value;
      if (f.type === 'number') v = f.value === '' ? 0 : Number(f.value);
      if (/\.value$/.test(f.dataset.path) && /^-?\d+(\.\d+)?$/.test(v)) v = Number(v);
      if (f.dataset.path === 'iqamah.roundTo') v = Number(v);
      setPath(cfg, f.dataset.path, v);
    });
    cfg.location.tz = String(cfg.location.tz || '').trim();
    cfg.iqamah.jumuah = $('jumuahTimes').value.split(',').map(function (s) { return s.trim(); }).filter(function (s) { return !!M.hm(s); });
  }

  /* ---------- live preview ---------- */
  var liveT;
  function sendLive() {
    var f = $('liveFrame');
    if (!f || !f.contentWindow || $('liveWrap').hidden) return;
    try { read(); } catch (e) { return; }
    f.contentWindow.postMessage({ type: 'salah-preview', cfg: JSON.parse(JSON.stringify(cfg)) }, location.origin);
  }
  function scaleLive() { var w = $('liveWrap'); $('liveFrame').style.transform = 'scale(' + (w.clientWidth / 1280) + ')'; }
  function queueLive() { clearTimeout(liveT); liveT = setTimeout(sendLive, 300); }
  $('appView').addEventListener('input', queueLive);
  $('appView').addEventListener('change', queueLive);
  window.addEventListener('resize', scaleLive);
  window.addEventListener('message', function (ev) { if (ev.origin === location.origin && ev.data && ev.data.type === 'salah-preview-ready') { scaleLive(); sendLive(); } });
  $('liveToggle').onclick = function () { var w = $('liveWrap'); w.hidden = !w.hidden; this.textContent = w.hidden ? 'Show' : 'Hide'; if (!w.hidden) { scaleLive(); sendLive(); } };

  /* ---------- save ---------- */
  $('saveBtn').onclick = function () {
    read();
    if (!M.validTimeZone(cfg.location.tz)) {
      msg('Enter a valid IANA time zone such as Pacific/Auckland or Europe/London.', true);
      return;
    }
    if (!isFinite(cfg.location.lat) || cfg.location.lat < -90 || cfg.location.lat > 90 || !isFinite(cfg.location.lon) || cfg.location.lon < -180 || cfg.location.lon > 180) {
      msg('Latitude must be between -90 and 90, and longitude between -180 and 180.', true);
      return;
    }
    var p = serverMode ? api('PUT', 'config', cfg) : Promise.resolve(M.writeLocal(cfg));
    p.then(function () { msg('Saved. The screen updates within 1 minute.'); preview(); }).catch(function (e) { msg(e.message, true); if (/log in/.test(e.message)) showAuth('login'); });
  };
  $('logoutBtn').onclick = function () { api('POST', 'logout', {}).then(function () { location.reload(); }); };
  $('presetBtn').onclick = function () {
    read();
    var preset = cfg.site.mode === 'masjid' ? M.MASJID_PRESET : { display: { showStartEnd: true, showIqamah: false, showWeather: true, showSlides: false }, night: { enabled: true } };
    cfg = M.merge(cfg, preset); fill(); msg('Recommended settings applied. Press Save to keep them.');
  };

  /* ---------- today preview ---------- */
  function preview() {
    try {
      if (!M.validTimeZone(cfg.location.tz)) throw new Error('invalid time zone ' + (cfg.location.tz || '(empty)'));
      var s = M.schedule(cfg, new Date()), rows = s.rows.map(function (r) {
        return '<tr><td>' + r.key + '</td><td>' + M.fmtTime(r.start, cfg) + '</td><td>' + M.fmtTime(r.end, cfg) + '</td><td>' + M.fmtTime(r.iqamah, cfg) + '</td></tr>';
      }).join('');
      $('preview').innerHTML = '<table><tr><th>Prayer</th><th>Starts</th><th>Ends</th><th>Iqamah</th></tr>' + rows + '</table><p class="help">Source: ' + (s.source === 'timetable' ? 'your timetable' : 'calculation') + '. Sunrise ' + M.fmtTime(s.sunrise, cfg) + '.</p>';
    } catch (e) { $('preview').textContent = 'Check the location and time zone: ' + e.message; }
  }

  /* ---------- city search (Open-Meteo geocoding, no key) ---------- */
  var searchT;
  $('citySearch').addEventListener('input', function () {
    clearTimeout(searchT); var q = this.value.trim(); if (q.length < 3) return;
    searchT = setTimeout(function () {
      fetch('https://geocoding-api.open-meteo.com/v1/search?count=6&language=en&name=' + encodeURIComponent(q)).then(function (r) { return r.json(); }).then(function (j) {
        var box = $('cityResults'); box.textContent = '';
        (j.results || []).forEach(function (c) {
          var b = document.createElement('button'); b.type = 'button'; b.className = 'btn ghost';
          b.textContent = [c.name, c.admin1, c.country].filter(Boolean).join(', ');
          b.onclick = function () {
            read(); cfg.location = { name: c.name + ', ' + c.country, lat: +c.latitude.toFixed(4), lon: +c.longitude.toFixed(4), tz: c.timezone };
            fill(); box.textContent = ''; msg('Location set to ' + cfg.location.name + '. Press Save.');
          };
          box.appendChild(b);
        });
      }).catch(function () { $('cityResults').textContent = 'Search needs internet. You can type latitude, longitude and time zone yourself.'; });
    }, 400);
  });

  /* ---------- images ---------- */
  function uploadImage(file) {
    if (serverMode) {
      var fd = new FormData(); fd.append('file', file);
      return fetch('../api/upload', { method: 'POST', headers: { 'X-Salah-Screen': '1' }, body: fd }).then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j.url; }); });
    }
    return new Promise(function (res, rej) { // browser only: shrink and keep as data URL
      var img = new Image(), url = URL.createObjectURL(file);
      img.onload = function () {
        var s = Math.min(1, 1280 / Math.max(img.width, img.height)), c = document.createElement('canvas');
        c.width = Math.round(img.width * s); c.height = Math.round(img.height * s);
        c.getContext('2d').drawImage(img, 0, 0, c.width, c.height); URL.revokeObjectURL(url);
        res(c.toDataURL('image/jpeg', 0.85));
      };
      img.onerror = function () { URL.revokeObjectURL(url); rej(new Error('Could not read that image')); };
      img.src = url;
    });
  }
  function showLogo() {
    var l = $('logoPreview'), u = M.safeImg(cfg.site.logo);
    l.hidden = !u;
    if (u) l.src = u; else l.removeAttribute('src');
  }
  $('logoFile').onchange = function () { var f = this.files[0]; if (!f) return; uploadImage(f).then(function (u) { cfg.site.logo = u; showLogo(); msg('Logo added. Press Save.'); }).catch(function (e) { msg(e.message, true); }); };
  $('logoClear').onclick = function () { cfg.site.logo = ''; showLogo(); };

  /* ---------- Adhan audio ---------- */
  function uploadAudio(file) {
    if (file.size > 8 * 1024 * 1024) return Promise.reject(new Error('Audio file must be smaller than 8 MB'));
    if (serverMode) {
      var fd = new FormData(); fd.append('file', file);
      return fetch('../api/upload', { method: 'POST', headers: { 'X-Salah-Screen': '1' }, body: fd }).then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j.url; }); });
    }
    if (file.size > 3 * 1024 * 1024) return Promise.reject(new Error('In browser only mode the audio file must be smaller than 3 MB'));
    return new Promise(function (res, rej) {
      var fr = new FileReader();
      fr.onload = function () { var u = M.safeAudio(String(fr.result).replace(/^data:audio\/[^;]+;/, function (m) { return /ogg/.test(m) ? 'data:audio/ogg;' : 'data:audio/mpeg;'; })); u ? res(u) : rej(new Error('Only MP3 or OGG audio is allowed')); };
      fr.onerror = function () { rej(new Error('Could not read that file')); };
      fr.readAsDataURL(file);
    });
  }
  function showAdhan() {
    var a = cfg.adhan || {};
    $('adhanInfo').textContent = 'Adhan: ' + (M.safeAudio(a.sound) ? 'your uploaded file' : 'built in recording') + '. Fajr: ' + (M.safeAudio(a.fajrSound) ? 'your uploaded file' : 'same as the other prayers') + '.';
  }
  function adhanUpload(key) {
    return function () { var f = this.files[0]; if (!f) return; uploadAudio(f).then(function (u) { cfg.adhan[key] = u; showAdhan(); msg('Adhan sound added. Press Save.'); }).catch(function (e) { msg(e.message, true); }); };
  }
  $('adhanFile').onchange = adhanUpload('sound');
  $('adhanFajrFile').onchange = adhanUpload('fajrSound');
  $('adhanReset').onclick = function () { cfg.adhan.sound = ''; cfg.adhan.fajrSound = ''; showAdhan(); msg('Built in Adhan selected. Press Save.'); };
  var testAudio = null;
  $('adhanTest').onclick = function () {
    if (testAudio && !testAudio.paused) { testAudio.pause(); this.textContent = 'Play test'; return; }
    var btn = this;
    testAudio = new Audio(M.safeAudio(cfg.adhan.sound) || '../display/adhan.mp3');
    testAudio.volume = Math.min(1, Math.max(0.01, (Number($('appView').querySelector('[data-path="adhan.volume"]').value) || 80) / 100));
    testAudio.onended = function () { btn.textContent = 'Play test'; };
    testAudio.play().then(function () { btn.textContent = 'Stop test'; }).catch(function () { msg('This browser could not play the sound.', true); });
  };

  /* ---------- slides ---------- */
  var DAYS = ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat'];
  function renderSlides() {
    var list = $('slideList'); list.textContent = '';
    (Array.isArray(cfg.slides) ? cfg.slides : []).forEach(function (s, i) {
      var n = $('slideTpl').content.firstElementChild.cloneNode(true);
      var q = function (c) { return n.querySelector(c); };
      var isImg = s.type === 'image';
      q('.s-kind').textContent = isImg ? 'Image slide' : 'Text slide';
      Array.prototype.forEach.call(n.querySelectorAll(isImg ? '.only-text' : '.only-image'), function (x) { x.hidden = true; });
      q('.s-enabled').checked = s.enabled !== false;
      q('.s-title').value = s.title || ''; q('.s-body').value = s.body || ''; q('.s-source').value = s.source || '';
      q('.s-from').value = s.from || ''; q('.s-to').value = s.to || ''; q('.s-dur').value = s.duration || '';
      var imgSrc = isImg ? M.safeImg(s.image) : '';
      if (imgSrc) q('.s-img').src = imgSrc; else q('.s-img').hidden = true;
      var days = q('.days');
      DAYS.forEach(function (d, k) {
        var lb = document.createElement('label'); lb.className = 'chk';
        var cb = document.createElement('input'); cb.type = 'checkbox'; cb.checked = !s.days || !s.days.length || s.days.indexOf(k) >= 0;
        cb.onchange = function () { var all = Array.prototype.map.call(days.querySelectorAll('input'), function (x, j) { return x.checked ? j : -1; }).filter(function (j) { return j >= 0; }); s.days = all.length === 7 ? [] : all; };
        lb.appendChild(cb); lb.appendChild(document.createTextNode(' ' + d)); days.appendChild(lb);
      });
      function bind(cls, key, num) { q(cls).oninput = function () { s[key] = num ? (Math.max(5, Number(this.value)) || undefined) : this.value; }; }
      bind('.s-title', 'title'); bind('.s-body', 'body'); bind('.s-source', 'source'); bind('.s-from', 'from'); bind('.s-to', 'to'); bind('.s-dur', 'duration', true);
      q('.s-enabled').onchange = function () { s.enabled = this.checked; };
      q('.s-file').onchange = function () { var f = this.files[0]; if (!f) return; uploadImage(f).then(function (u) { s.image = u; renderSlides(); msg('Image added. Press Save.'); }).catch(function (e) { msg(e.message, true); }); };
      q('.s-del').onclick = function () { cfg.slides.splice(i, 1); renderSlides(); };
      q('.s-up').onclick = function () { if (i > 0) { cfg.slides.splice(i - 1, 0, cfg.slides.splice(i, 1)[0]); renderSlides(); } };
      q('.s-down').onclick = function () { if (i < cfg.slides.length - 1) { cfg.slides.splice(i + 1, 0, cfg.slides.splice(i, 1)[0]); renderSlides(); } };
      list.appendChild(n);
    });
  }
  function addSlide(type) { cfg.slides = Array.isArray(cfg.slides) ? cfg.slides : []; cfg.slides.push({ id: Date.now().toString(36), type: type, enabled: true, days: [] }); renderSlides(); }
  $('addText').onclick = function () { addSlide('text'); };
  $('addImage').onclick = function () { addSlide('image'); };

  /* ---------- backup and password ---------- */
  $('exportBtn').onclick = function () {
    read();
    var a = document.createElement('a');
    a.href = URL.createObjectURL(new Blob([JSON.stringify(cfg, null, 2)], { type: 'application/json' }));
    a.download = 'salah-screen-settings.json'; a.click();
  };
  $('importFile').onchange = function () {
    var f = this.files[0]; if (!f) return;
    f.text().then(function (t) { cfg = M.withDefaults(JSON.parse(t)); fill(); renderSlides(); preview(); msg('Settings loaded. Press Save to apply them.'); }).catch(function () { msg('That file is not a settings backup', true); });
  };
  $('pwBtn').onclick = function () {
    api('POST', 'password', { password: $('curPw').value, newPassword: $('newPw').value })
      .then(function () { $('curPw').value = $('newPw').value = ''; msg('Password changed.'); }).catch(function (e) { msg(e.message, true); });
  };
})();
