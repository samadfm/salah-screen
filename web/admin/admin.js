/* Salah Screen admin console. SPDX-License-Identifier: AGPL-3.0-or-later */
(function () {
  'use strict';
  var M = window.SalahScreen, cfg = M.withDefaults(null), serverMode = false, serverVersion = '';
  var me = null, site = 'main', perm = 'edit', familyAccountsEnabled = false, lastScreenLink = '', familyRenderID = 0;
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
    if (updateChecked || !/^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.test(cur)) return;
    updateChecked = true;
    fetch('https://api.github.com/repos/samadfm/salah-screen/releases/latest').then(function (r) { return r.json(); }).then(function (j) {
      if (!M.isNewerRelease(cur, j.tag_name || '')) return;
      var b = $('banner'); b.hidden = false;
      b.textContent = 'Version ' + j.tag_name + ' is available (you have ' + cur + '). Raspberry Pi, Linux and Windows installs update themselves within a day. Docker: run docker pull ghcr.io/samadfm/salah-screen and restart the container.';
    }).catch(function () { });
  }

  function showAuth(kind) {
    $('authView').hidden = false; $('appView').hidden = true;
    var setup = kind === 'setup';
    $('authTitle').textContent = setup ? 'Create the admin password' : 'Log in';
    $('authHelp').textContent = setup ? 'Enter the 12 digit setup code shown in the server log (also in data/setup-code.txt), then choose a password of 10 or more characters.' : '';
    $('codeRow').hidden = !setup; $('pw2Row').hidden = !setup; $('userRow').hidden = setup;
    $('pw').autocomplete = setup ? 'new-password' : 'current-password';
    $('authBtn').textContent = setup ? 'Create password' : 'Log in';
    $('authForm').onsubmit = function (e) {
      e.preventDefault(); $('authErr').textContent = '';
      var p;
      if (setup) {
        if ($('pw').value !== $('pw2').value) { $('authErr').textContent = 'The passwords do not match'; return; }
        p = api('POST', 'setup', { setupCode: $('setupCode').value, newPassword: $('pw').value });
      } else p = api('POST', 'login', { username: $('user').value, password: $('pw').value });
      p.then(function () { $('authView').hidden = true; start(); }).catch(function (er) { $('authErr').textContent = er.message; });
    };
  }

  function start() {
    $('appView').hidden = false;
    $('logoutBtn').hidden = !serverMode;
    if (!serverMode) { $('familyTabBtn').hidden = true; $('trackerTabBtn').hidden = true; cfg = M.withDefaults(M.readLocal()); buildDynamic(); fill(); renderSlides(); preview(); return; }
    api('GET', 'me').then(function (j) {
      me = j;
      if (me.main) checkUpdate(serverVersion);
      $('familySignup').disabled = !me.main;
      $('separateFamilyAccounts').disabled = !me.main;
      $('familyAdminControls').hidden = !me.main;
      if (me.main) api('GET', 'security/family-accounts').then(function(v){familyAccountsEnabled=!!v.enabled;$('separateFamilyAccounts').checked=familyAccountsEnabled;$('familiesTabBtn').hidden=!familyAccountsEnabled;$('familySignup').parentElement.hidden=!familyAccountsEnabled;$('familyAdminControls').hidden=!familyAccountsEnabled; if(familyAccountsEnabled)api('GET','family/signup').then(function(x){$('familySignup').checked=!!x.enabled;}).catch(function(){});}).catch(function(){});
      else $('familiesTabBtn').hidden = true;
      var sites = me.sites || [], saved = '';
      try { saved = localStorage.getItem('salahscreen.adminSite') || ''; } catch (e) { }
      site = sites.some(function (x) { return x.id === saved; }) ? saved : (sites[0] ? sites[0].id : 'main');
      var sel = $('siteSel'); sel.textContent = '';
      sites.forEach(function (x) { var o = document.createElement('option'); o.value = x.id; o.textContent = x.name + (x.perm === 'view' ? ' (view only)' : ''); sel.appendChild(o); });
      sel.value = site;
      $('siteBar').hidden = false;
      $('sitesTabBtn').hidden = !me.main;
      if (!sites.length) { msg('No site has been shared with you yet. Ask the main admin.', true); return; }
      loadSite();
    }).catch(function (e) { msg(e.message, true); showAuth('login'); });
  }
  function siteQ() { return site === 'main' ? '' : '?site=' + encodeURIComponent(site); }
  function loadSite() {
    var x = (me.sites || []).filter(function (v) { return v.id === site; })[0];
    perm = x ? x.perm : 'view';
    $('saveBtn').disabled = perm !== 'edit';
    $('sitePerm').textContent = perm === 'edit' ? '' : 'You can view this site but not change it.';
    $('screenLink').href = $('openDisp').href = '../display/' + siteQ();
    fetch('../api/config' + siteQ(), { cache: 'no-store' }).then(function (r) { return r.json(); }).then(function (j) {
      cfg = M.withDefaults(j); buildDynamic(); fill(); renderSlides(); preview();
      var home = cfg.site.mode !== 'masjid';
      $('familyTabBtn').hidden = !home; $('trackerTabBtn').hidden = !home;
      var activeTab = document.querySelector('#tabs button.on')?.dataset.tab;
      if (!home && ['family','tracker'].includes(activeTab)) document.querySelector('#tabs button[data-tab="general"]').click();
      if (home && activeTab === 'family') renderHomeFamily();
      if (home && activeTab === 'tracker') renderTracker();
      msg(perm === 'edit' ? '' : 'View only: you cannot save changes to this site.', perm !== 'edit');
    });
  }
  $('siteSel').onchange = function () {
    site = this.value;
    lastScreenLink = '';
    dash.data = null; dash.sel = null; dash.child = 'all';
    try { localStorage.setItem('salahscreen.adminSite', site); } catch (e) { }
    loadSite();
  };

  /* ---------- sites and admins (main admin) ---------- */
  function el(tag, text, cls) { var e = document.createElement(tag); if (text != null) e.textContent = text; if (cls) e.className = cls; return e; }
  function btn(text, fn, ghost) { var b = el('button', text, ghost ? 'btn ghost' : 'btn'); b.type = 'button'; b.onclick = fn; return b; }
  function famApi(method, path, body) { return api(method, 'admin/family' + path + (path.indexOf('?') >= 0 ? '&' : '?') + 'site=' + encodeURIComponent(site), body); }
  function copyText(text) {
    var done = function () { msg('Copied.'); };
    var fail = function () { msg('Could not copy. Select the link and copy it by hand.', true); };
    if (navigator.clipboard && navigator.clipboard.writeText) navigator.clipboard.writeText(text).then(done, fail); else fail();
  }
  function childPageLink() { return location.origin + '/track/?site=' + encodeURIComponent(site); }
  function childAvatarUrl(c) { return '../api/admin/family/children/' + encodeURIComponent(c.id) + '/avatar?site=' + encodeURIComponent(site) + '&v=' + encodeURIComponent(c.avatar); }
  function childThumb(c) {
    if (c.avatar) { var img = el('img', null, 'child-thumb'); img.src = childAvatarUrl(c); img.alt = ''; return img; }
    return el('span', (c.displayName || c.name || '?').charAt(0).toUpperCase(), 'child-thumb initial');
  }

  // Box that tells the parent how a child opens the tracker: link, QR code and 3 steps.
  function childAccessBox(f) {
    var link = childPageLink(), box = el('div', null, 'child-box');
    box.appendChild(el('h3', 'For your children'));
    box.appendChild(el('p', "Open this on your child's phone or tablet:"));
    box.appendChild(el('p', link, 'child-link'));
    box.appendChild(btn('Copy link', function () { copyText(link); }, true));
    var qr = el('div', null, 'qr-box');
    try { qr.appendChild(M.qrSvg(link, 'QR code for ' + link)); } catch (e) { qr.appendChild(el('p', 'The QR code could not be made for this link.', 'help')); }
    box.appendChild(qr);
    var steps = el('ol', null, 'child-steps');
    ['Enter the family code, your first name and your PIN.', 'Tap Add to Home screen.', 'Tap a prayer when you pray it.'].forEach(function (s) { steps.appendChild(el('li', s)); });
    box.appendChild(steps);
    box.appendChild(btn('Print instructions', function () { printChildCards(f, link); }, true));
    return box;
  }

  // One card per child with the link, QR code, family code and name. The PIN is never printed.
  function printChildCards(f, link) {
    var old = $('printCards'); if (old) old.remove();
    var wrap = el('section', null, 'print-cards'); wrap.id = 'printCards';
    var kids = (f.children && f.children.length) ? f.children : [{ name: '' }];
    kids.forEach(function (c) {
      var card = el('article', null, 'print-card');
      card.appendChild(el('h2', c.name ? 'Prayer tracker for ' + c.name : 'Prayer tracker'));
      card.appendChild(el('p', "Open this on your phone or tablet:"));
      card.appendChild(el('p', link, 'child-link'));
      try { card.appendChild(M.qrSvg(link, 'QR code for ' + link)); } catch (e) { }
      card.appendChild(el('p', 'Family code: ' + f.code, 'print-code'));
      if (c.name) card.appendChild(el('p', 'Your name: ' + c.name));
      var steps = el('ol');
      ['Enter the family code, your first name and your PIN.', 'Tap Add to Home screen.', 'Tap a prayer when you pray it.'].forEach(function (s) { steps.appendChild(el('li', s)); });
      card.appendChild(steps);
      card.appendChild(el('p', 'Ask your parent for your PIN.'));
      wrap.appendChild(card);
    });
    document.body.appendChild(wrap);
    document.body.classList.add('printing');
    var cleanup = function () { document.body.classList.remove('printing'); wrap.remove(); window.removeEventListener('afterprint', cleanup); };
    window.addEventListener('afterprint', cleanup);
    window.print();
  }

  // Parent editor for a child's profile: display name, age, date of birth and picture.
  function childProfileEditor(c, canEdit) {
    var box = el('div', null, 'profile-edit'), base = '/children/' + encodeURIComponent(c.id);
    var name = document.createElement('input'); name.maxLength = 40; name.placeholder = 'Display name'; name.value = c.displayName || ''; name.setAttribute('aria-label', 'Display name');
    var age = document.createElement('input'); age.type = 'number'; age.min = '0'; age.max = '120'; age.placeholder = 'Age'; age.value = c.age ? String(c.age) : ''; age.setAttribute('aria-label', 'Age');
    var dob = document.createElement('input'); dob.type = 'date'; dob.value = c.birthdate || ''; dob.setAttribute('aria-label', 'Date of birth');
    var file = document.createElement('input'); file.type = 'file'; file.accept = 'image/png,image/jpeg,image/webp'; file.setAttribute('aria-label', 'Profile picture');
    [name, age, dob, file].forEach(function (i) { i.disabled = !canEdit; box.appendChild(i); });
    if (!canEdit) return box;
    box.appendChild(btn('Save profile', function () {
      famApi('PUT', base + '/profile', { displayName: name.value, age: Number(age.value) || 0, birthdate: dob.value }).then(renderHomeFamily).catch(function (e) { msg(e.message, true); });
    }));
    box.appendChild(btn('Upload picture', function () {
      var chosen = file.files && file.files[0];
      if (!chosen) { msg('Choose a picture first.', true); return; }
      M.scalePicture(chosen, 512).then(function (blob) {
        var data = new FormData(); data.append('file', blob, 'picture.jpg');
        return fetch('../api/admin/family' + base + '/avatar?site=' + encodeURIComponent(site), { method: 'POST', headers: { 'X-Salah-Screen': '1' }, body: data });
      }).then(function (r) { return r.json().catch(function () { return {}; }).then(function (j) { if (!r.ok) throw new Error(j.error || 'Could not save that picture'); }); })
        .then(renderHomeFamily).catch(function (e) { msg(e.message, true); });
    }, true));
    if (c.avatar) box.appendChild(btn('Remove picture', function () { famApi('DELETE', base + '/avatar').then(renderHomeFamily).catch(function (e) { msg(e.message, true); }); }, true));
    return box;
  }

  function renderHomeFamily() {
    if (perm !== 'edit' && perm !== 'view') return;
    var requestID = ++familyRenderID;
    $('homeFamily').textContent = '';
    famApi('GET', '').then(function (f) {
      if (requestID !== familyRenderID) return;
      var root = $('homeFamily'), canEdit = perm === 'edit';
      root.appendChild(el('p', 'Family code: ' + f.code));
      root.appendChild(btn('Copy family code', function () { copyText(f.code); }, true));
      root.appendChild(btn('Make new code', function () { famApi('POST', '/code', {}).then(renderHomeFamily).catch(function (e) { msg(e.message, true); }); }, true));
      root.appendChild(childAccessBox(f));

      var form = el('form'); form.className = 'grid3';
      var name = document.createElement('input'); name.maxLength = 40; name.required = true; name.placeholder = 'First name'; name.setAttribute('aria-label', 'Child first name');
      var colour = document.createElement('select'); colour.setAttribute('aria-label', 'Child colour'); ['blue', 'green', 'pink', 'purple', 'orange', 'teal', 'yellow', 'red'].forEach(function (c) { var o = el('option', c); o.value = c; colour.appendChild(o); });
      var add = btn('Add child', function () {
        if (!name.value.trim()) return;
        var childName = name.value.trim(), pin = String(Math.floor(100000 + Math.random() * 900000));
        famApi('POST', '/children', { name: childName, colour: colour.value, pin: pin }).then(function () { alert('PIN for ' + childName + ': ' + pin + '\nShow this once to your child.'); renderHomeFamily(); }).catch(function (x) { msg(x.message, true); });
      });
      form.appendChild(name); form.appendChild(colour); form.appendChild(add);
      root.appendChild(el('h3', 'Children'));
      if (canEdit) root.appendChild(form);

      (f.children || []).forEach(function (c) {
        var row = el('article', null, 'adm-row'), head = el('div', null, 'child-head');
        head.appendChild(childThumb(c));
        var info = el('div'), details = ['Signs in as ' + c.name];
        if (c.displayName) details.push('shown as ' + c.displayName);
        if (c.age) details.push('age ' + c.age);
        if (c.birthdate) details.push('born ' + c.birthdate);
        info.appendChild(el('strong', c.name + ' (' + c.colour + ')'));
        info.appendChild(el('span', details.join(' · '), 'help'));
        head.appendChild(info); row.appendChild(head);
        var editor = childProfileEditor(c, canEdit); editor.hidden = true;
        row.appendChild(btn('Profile', function () { editor.hidden = !editor.hidden; }, true));
        if (canEdit) {
          row.appendChild(btn('Edit', function () { var n = prompt('Child name', c.name); if (!n) return; var col = prompt('Colour: blue, green, pink, purple, orange, teal, yellow or red', c.colour); famApi('PUT', '/children/' + encodeURIComponent(c.id), { name: n, colour: col }).then(renderHomeFamily).catch(function (e) { msg(e.message, true); }); }, true));
          row.appendChild(btn('Reset PIN', function () { var pin = String(Math.floor(100000 + Math.random() * 900000)); famApi('PUT', '/children/' + encodeURIComponent(c.id) + '/pin', { pin: pin }).then(function () { alert('New PIN for ' + c.name + ': ' + pin); }).catch(function (e) { msg(e.message, true); }); }, true));
          row.appendChild(btn('Sign out devices', function () { famApi('POST', '/children/' + encodeURIComponent(c.id) + '/signout', {}).then(renderHomeFamily); }, true));
          row.appendChild(btn('Remove child', function () { if (confirm('Remove ' + c.name + ' and their prayer history?')) famApi('DELETE', '/children/' + encodeURIComponent(c.id)).then(renderHomeFamily); }, true));
        }
        row.appendChild(editor);
        root.appendChild(row);
      });

      root.appendChild(el('h3', 'Home screen and scores'));
      function save(patch) {
        var body = Object.assign({ showScore: f.showScore, showHome: f.showHome, showEveryScreen: f.showEveryScreen, showPhotos: f.showPhotos, weights: f.weights }, patch);
        return famApi('PUT', '/settings', body);
      }
      function checkbox(text, checked, onChange, help) {
        var box = document.createElement('input'); box.type = 'checkbox'; box.checked = !!checked; box.disabled = !canEdit;
        var label = el('label', ' ' + text); label.prepend(box); root.appendChild(label);
        if (help) root.appendChild(el('p', help, 'help'));
        box.onchange = function () { onChange(box.checked).then(renderHomeFamily).catch(function (e) { msg(e.message, true); renderHomeFamily(); }); };
        return box;
      }
      checkbox('Show score to children', f.showScore, function (v) { return save({ showScore: v }); });
      root.appendChild(el('p', 'Score weights (Fard on time / Fard Qaza / Sunnah / Nafl): ' + f.weights.fardOnTime + ' / ' + f.weights.fardQaza + ' / ' + f.weights.sunnah + ' / ' + f.weights.nafl));
      root.appendChild(el('p', 'The Sunnah share is 4 times the Sunnah weight (20 by default), spread over the scored Sunnah items including Witr. Asr Sunnah is optional and not scored. The Nafl share is up to 2 times the Nafl weight.', 'help'));
      if (canEdit) root.appendChild(btn('Edit score weights', function () {
        var values = ['fardOnTime', 'fardQaza', 'sunnah', 'nafl'].map(function (k) { return prompt(k + ' weight', f.weights[k]); });
        if (values.some(function (v) { return v === null; })) return;
        save({ weights: { fardOnTime: +values[0], fardQaza: +values[1], sunnah: +values[2], nafl: +values[3] } }).then(renderHomeFamily).catch(function (e) { msg(e.message, true); });
      }, true));
      checkbox('Show children on the home screen', f.showHome, function (v) { return save({ showHome: v }); },
        'The panel then appears on the display of the computer that runs Salah Screen, with no new link.');
      if (f.showHome) {
        checkbox('Show on every screen in this home', f.showEveryScreen, function (v) { return save({ showEveryScreen: v }); },
          "Anyone on the home Wi-Fi who opens the display link will then see the children's first names and stars.");
        checkbox('Show profile pictures on the home screen', f.showPhotos, function (v) { return save({ showPhotos: v }); });
        root.appendChild(el('p', f.hasScreenKey ? 'A secret link for one other screen is active. The key is only shown when you make a new link.' : 'No secret link has been made. You only need one to show the panel on one other screen without turning on Show on every screen.', 'help'));
        function showTV(link) { lastScreenLink = link; root.appendChild(el('p', link, 'child-link')); root.appendChild(btn('Copy link', function () { copyText(lastScreenLink); }, true)); }
        if (lastScreenLink) showTV(lastScreenLink);
        if (canEdit) {
          root.appendChild(btn('Copy link for one other screen', function () {
            save({ newScreenKey: true }).then(function (r) {
              var link = location.origin + '/display/?site=' + encodeURIComponent(site) + '&family=' + encodeURIComponent(r.screenKey);
              lastScreenLink = link; copyText(link); renderHomeFamily();
            }).catch(function (e) { msg(e.message, true); });
          }, true));
          root.appendChild(btn('Stop old links', function () { lastScreenLink = ''; save({ revokeScreenKey: true }).then(renderHomeFamily).catch(function (e) { msg(e.message, true); }); }, true));
        }
      }
    }).catch(function (e) { msg(e.message, true); });
  }
  var fardNames = ['fajr', 'zuhr', 'asr', 'maghrib', 'isha'];
  var sunnahItems = [['sunnah-fajr', 'Fajr 2 before'], ['sunnah-zuhr', 'Zuhr 4 before'], ['sunnah-zuhr-after', 'Zuhr 2 after'], ['sunnah-asr', 'Asr 4 before (optional)'], ['sunnah-maghrib', 'Maghrib 2 after'], ['sunnah-isha', 'Isha 2 after'], ['sunnah-witr', 'Witr']];
  var sunnahScored = ['sunnah-fajr', 'sunnah-zuhr', 'sunnah-zuhr-after', 'sunnah-maghrib', 'sunnah-isha', 'sunnah-witr'];
  var naflItems = [['nafl-tahajjud', 'Tahajjud'], ['nafl-ishraq', 'Ishraq'], ['nafl-duha', 'Duha (Chasht)'], ['nafl-awwabin', 'Awwabin'], ['nafl-other', 'Other nafl']];
  function dayStamp(d, tz) { if (tz) { try { var parts = new Intl.DateTimeFormat('en-CA', { timeZone: tz, year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(d), out = {}; parts.forEach(function (p) { out[p.type] = p.value; }); return out.year + '-' + out.month + '-' + out.day; } catch (e) { } } return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()); }
  function prayerSelect(value, values) { var s = document.createElement('select'); values.forEach(function (v) { var o = el('option', v[1]); o.value = v[0]; s.appendChild(o); }); s.value = value || values[0][0]; return s; }
  function scoreLine(log, weights) {
    weights = weights || { fardOnTime: 14, fardQaza: 7, sunnah: 5, nafl: 5 };
    var on = 0, qaza = 0, missed = 0, late = 0, sunnah = 0, nafl = 0;
    fardNames.forEach(function (k) { var item = log[k] || {}, v = item.fard; if (v === 'on-time') { on++; if (item.loggedLate) late++; } else if (v === 'qaza') qaza++; else if (v === 'missed') missed++; });
    sunnahItems.forEach(function (x) { if ((log[x[0]] || {}).sunnah) sunnah++; });
    var scoredDone = sunnahScored.filter(function (k) { return (log[k] || {}).sunnah; }).length;
    naflItems.forEach(function (x) { nafl += Number((log[x[0]] || {}).nafl || 0); });
    var fardPoints = on * weights.fardOnTime + qaza * weights.fardQaza, sunnahPoints = scoredDone * 4 * weights.sunnah / sunnahScored.length, naflPoints = Math.min(2, nafl) * weights.nafl;
    var maximum = 5 * Math.max(weights.fardOnTime, weights.fardQaza) + 4 * weights.sunnah + 2 * weights.nafl;
    var total = maximum ? Math.round(Math.min(100, (fardPoints + sunnahPoints + naflPoints) * 100 / maximum) * 100) / 100 : 0;
    return { on: on, qaza: qaza, missed: missed, late: late, sunnah: sunnah, nafl: nafl, fard: fardPoints, sunnahPoints: sunnahPoints, naflPoints: naflPoints, total: total };
  }
  // Prayer tracker dashboard for parents: summary cards, a daily score chart, prayer by prayer strength and a day by day sheet.
  var dash = { period: '7', child: 'all', from: '', to: '', sel: null, data: null };
  var childPalette = { blue: '#2563eb', green: '#16a34a', pink: '#db2777', purple: '#7c3aed', orange: '#ea580c', teal: '#0d9488', yellow: '#ca8a04', red: '#dc2626' };
  var prayerLabels = { fajr: 'Fajr', zuhr: 'Zuhr', asr: 'Asr', maghrib: 'Maghrib', isha: 'Isha' };
  function svgEl(tag, attrs, text) { var e = document.createElementNS('http://www.w3.org/2000/svg', tag); Object.keys(attrs || {}).forEach(function (k) { e.setAttribute(k, attrs[k]); }); if (text != null) e.textContent = text; return e; }
  function pad2(n) { return (n < 10 ? '0' : '') + n; }
  function addDays(stamp, n) { var d = new Date(stamp + 'T12:00:00'); d.setDate(d.getDate() + n); return d.getFullYear() + '-' + pad2(d.getMonth() + 1) + '-' + pad2(d.getDate()); }
  function fmtDay(stamp, opts) { return new Date(stamp + 'T12:00:00').toLocaleDateString(undefined, opts || { weekday: 'short', day: 'numeric', month: 'short' }); }
  function kidColour(c) { return childPalette[c.colour] || '#0b7a5a'; }
  function kidName(c) { return c.displayName || c.name || 'Child'; }
  function dashDates(today) {
    var out = [];
    if (dash.period !== 'custom') { for (var i = Number(dash.period) - 1; i >= 0; i--) out.push(addDays(today, -i)); return out; }
    var a = dash.from || addDays(today, -6), b = dash.to || today;
    if (a > b) { var t = a; a = b; b = t; }
    for (var d = a; d <= b && out.length < 370; d = addDays(d, 1)) out.push(d);
    return out;
  }
  function childStats(logs, dates, weights, today) {
    var s = { on: 0, qaza: 0, late: 0, sunnah: 0, nafl: 0, score: 0, active: 0, perfect: 0, count: 0, days: [], perPrayer: {} };
    fardNames.forEach(function (k) { s.perPrayer[k] = { on: 0, qaza: 0, total: 0 }; });
    dates.forEach(function (d) {
      var log = logs[d] || {}, sc = scoreLine(log, weights);
      s.days.push({ date: d, log: log, sc: sc, future: d > today });
      if (d > today) return;
      s.count++; s.on += sc.on; s.qaza += sc.qaza; s.late += sc.late; s.sunnah += sc.sunnah; s.nafl += sc.nafl; s.score += sc.total;
      if (Object.keys(log).length) s.active++;
      if (sc.on + sc.qaza === 5) s.perfect++;
      fardNames.forEach(function (k) { var v = (log[k] || {}).fard, p = s.perPrayer[k]; p.total++; if (v === 'on-time') p.on++; else if (v === 'qaza') p.qaza++; });
    });
    s.notMarked = Math.max(0, s.count * 5 - s.on - s.qaza);
    s.avg = s.count ? s.score / s.count : 0;
    s.stars = s.on + s.qaza + s.sunnah + s.nafl;
    s.onPct = s.count ? Math.round(s.on * 100 / (s.count * 5)) : 0;
    var streak = 0;
    for (var i = 0; i < 400; i++) { var sc2 = scoreLine(logs[addDays(today, -i)] || {}, weights); if (sc2.on + sc2.qaza === 5) streak++; else if (i > 0) break; }
    s.streak = streak;
    return s;
  }
  function renderTracker() {
    var root = $('trackerDash');
    if (!dash.data) { root.textContent = ''; root.appendChild(el('p', 'Loading prayers...', 'help')); }
    famApi('GET', '').then(function (f) {
      var kids = f.children || [], today = dayStamp(new Date(), f.timezone);
      if (!kids.length) { dash.data = null; dash.sel = null; root.textContent = ''; root.appendChild(el('p', 'Add your children in Family first. Their prayers will appear here.', 'help')); return; }
      return Promise.all(kids.map(function (c) { return famApi('GET', '/logs?child=' + encodeURIComponent(c.id)).then(function (v) { return { child: c, logs: v.logs || {} }; }); }))
        .then(function (rows) { dash.data = { f: f, rows: rows, today: today }; if (dash.child !== 'all' && !kids.some(function (c) { return c.id === dash.child; })) dash.child = 'all'; drawDash(); });
    }).catch(function (e) { msg(e.message, true); });
  }
  function segButton(group, value, label, current, onPick) {
    var b = el('button', label, 'seg' + (value === current ? ' on' : '')); b.type = 'button'; b.setAttribute('aria-pressed', String(value === current)); b.dataset.group = group;
    b.onclick = function () { onPick(value); }; return b;
  }
  function drawDash() {
    var D = dash.data, root = $('trackerDash'); if (!D) return;
    var dates = dashDates(D.today), weights = D.f.weights;
    var rows = D.rows.map(function (r) { return { child: r.child, logs: r.logs, st: childStats(r.logs, dates, weights, D.today) }; });
    var shown = dash.child === 'all' ? rows : rows.filter(function (r) { return r.child.id === dash.child; });
    root.textContent = '';
    // Toolbar: period and child filter
    var bar = el('div', null, 'dash-toolbar'), periods = el('div', null, 'seg-group');
    periods.setAttribute('role', 'group'); periods.setAttribute('aria-label', 'Period');
    [['1', 'Today'], ['7', '7 days'], ['30', '30 days'], ['90', '3 months'], ['custom', 'Custom']].forEach(function (p) { periods.appendChild(segButton('period', p[0], p[1], dash.period, function (v) { dash.period = v; dash.sel = null; drawDash(); })); });
    bar.appendChild(periods);
    if (dash.period === 'custom') {
      var range = el('div', null, 'dash-range'), from = document.createElement('input'), to = document.createElement('input');
      from.type = to.type = 'date'; from.value = dates[0]; to.value = dates[dates.length - 1]; from.max = to.max = D.today;
      from.setAttribute('aria-label', 'From'); to.setAttribute('aria-label', 'To');
      from.onchange = to.onchange = function () { dash.from = from.value; dash.to = to.value; drawDash(); };
      range.appendChild(from); range.appendChild(el('span', 'to')); range.appendChild(to); bar.appendChild(range);
    }
    var kidsSeg = el('div', null, 'seg-group'); kidsSeg.setAttribute('role', 'group'); kidsSeg.setAttribute('aria-label', 'Children');
    if (rows.length > 1) kidsSeg.appendChild(segButton('child', 'all', 'All children', dash.child, function (v) { dash.child = v; dash.sel = null; drawDash(); }));
    rows.forEach(function (r) { var b = segButton('child', r.child.id, kidName(r.child), dash.child, function (v) { dash.child = v; dash.sel = null; drawDash(); }); var dot = el('span', null, 'kid-dot c-' + (r.child.colour || 'green')); b.prepend(dot); kidsSeg.appendChild(b); });
    bar.appendChild(kidsSeg);
    bar.appendChild(btn('Download CSV', function () { downloadCsv(rows, dates); }, true));
    root.appendChild(bar);
    var span = dates.length === 1 ? fmtDay(dates[0], { weekday: 'long', day: 'numeric', month: 'long' }) : fmtDay(dates[0]) + ' to ' + fmtDay(dates[dates.length - 1]);
    root.appendChild(el('p', span + (D.f.showScore ? '' : '. Children see their stars; scores are only shown to you.'), 'help'));
    // Summary cards
    var cards = el('div', null, 'dash-cards');
    shown.forEach(function (r) { cards.appendChild(kidCard(r, D)); });
    root.appendChild(cards);
    if (dates.length > 1) root.appendChild(chartCard('Daily score', (dates.length > 14 ? 'The bold line is the 7 day average; dots are single days. ' : '') + 'Tap a dot to open that day.', scoreChart(shown, dates, D.today)));
    if (dates.length > 1) root.appendChild(chartCard('Prayer by prayer', 'On time and made up, out of every prayer in this period. It shows which prayer needs the most encouragement.', prayerBars(shown)));
    var sheets = el('div', null, 'dash-sheets');
    shown.forEach(function (r) { sheets.appendChild(daySheet(r, dates, D)); });
    root.appendChild(chartCard('Day by day', 'Tap a day to see the details or correct it.', sheets));
    var legend = el('div', null, 'dash-legend');
    [['on-time', 'On time'], ['late', 'On time, marked later'], ['qaza', 'Made up (Qaza)'], ['none', 'Not marked']].forEach(function (x) { var item = el('span'); item.appendChild(el('i', null, 'pdot ' + x[0])); item.appendChild(document.createTextNode(x[1])); legend.appendChild(item); });
    root.appendChild(legend);
    if (dash.sel) showDay(dash.sel.childId, dash.sel.date);
  }
  function kidCard(r, D) {
    var c = r.child, s = r.st, card = el('article', null, 'kid-card'); card.dataset.colour = c.colour || '';
    var head = el('div', null, 'kid-head'); head.appendChild(childThumb(c));
    var who = el('div'); who.appendChild(el('strong', kidName(c))); who.appendChild(el('span', s.streak ? 'Streak: ' + s.streak + ' day' + (s.streak === 1 ? '' : 's') + ' with all 5' : 'Every prayer is a fresh start', 'muted'));
    head.appendChild(who); card.appendChild(head);
    var body = el('div', null, 'kid-body');
    body.appendChild(ring(s.avg, kidColour(c)));
    var grid = el('div', null, 'kid-stats');
    [['On time', s.onPct + '%'], ['Made up', s.qaza], ['Not marked', s.notMarked], ['Sunnah', s.sunnah], ['Nafl', s.nafl], ['Stars', s.stars]].forEach(function (x) { var cell = el('div', null, 'stat'); cell.appendChild(el('b', String(x[1]))); cell.appendChild(el('span', x[0])); grid.appendChild(cell); });
    body.appendChild(grid); card.appendChild(body);
    var todayLog = r.logs[D.today] || {}, dots = el('div', null, 'kid-today'); dots.appendChild(el('span', 'Today', 'muted'));
    fardNames.forEach(function (k) { var it = todayLog[k] || {}, v = it.fard === 'on-time' ? (it.loggedLate ? 'late' : 'on-time') : it.fard === 'qaza' ? 'qaza' : 'none'; var d = el('span', prayerLabels[k].charAt(0), 'pdot big ' + v); var label = prayerLabels[k] + ': ' + (v === 'none' ? 'not marked' : v === 'qaza' ? 'made up' : v === 'late' ? 'on time, marked later' : 'on time'); d.title = label; d.setAttribute('role', 'img'); d.setAttribute('aria-label', label); dots.appendChild(d); });
    card.appendChild(dots);
    if (s.late) card.appendChild(el('p', s.late + ' prayer' + (s.late === 1 ? ' was' : 's were') + ' marked On time after the time ended. Tap the day below to check.', 'help'));
    return card;
  }
  function ring(value, colour) {
    var r = 34, circ = 2 * Math.PI * r, v = Math.max(0, Math.min(100, value || 0));
    var s = svgEl('svg', { viewBox: '0 0 84 84', class: 'ring', role: 'img', 'aria-label': 'Average score ' + v.toFixed(0) + ' out of 100' });
    s.appendChild(svgEl('circle', { cx: 42, cy: 42, r: r, class: 'ring-bg' }));
    s.appendChild(svgEl('circle', { cx: 42, cy: 42, r: r, class: 'ring-fg', stroke: colour, 'stroke-dasharray': (circ * v / 100).toFixed(1) + ' ' + circ.toFixed(1), transform: 'rotate(-90 42 42)' }));
    s.appendChild(svgEl('text', { x: 42, y: 45, class: 'ring-num' }, v.toFixed(0)));
    s.appendChild(svgEl('text', { x: 42, y: 60, class: 'ring-sub' }, 'score'));
    return s;
  }
  function chartCard(title, help, content) { var c = el('section', null, 'dash-panel'); c.appendChild(el('h3', title)); if (help) c.appendChild(el('p', help, 'help')); c.appendChild(content); return c; }
  function scoreChart(shown, dates, today) {
    var W = 760, H = 240, L = 34, R = 12, T = 12, B = 30, wrap = el('div', null, 'chart-wrap');
    var s = svgEl('svg', { viewBox: '0 0 ' + W + ' ' + H, class: 'chart', role: 'group', 'aria-label': 'Daily score for each child' });
    var x = function (i) { return L + (dates.length === 1 ? (W - L - R) / 2 : i * (W - L - R) / (dates.length - 1)); }, y = function (v) { return T + (100 - v) * (H - T - B) / 100; };
    [0, 25, 50, 75, 100].forEach(function (v) { s.appendChild(svgEl('line', { x1: L, x2: W - R, y1: y(v), y2: y(v), class: 'grid' })); s.appendChild(svgEl('text', { x: L - 6, y: y(v) + 4, class: 'axis end' }, String(v))); });
    var step = Math.max(1, Math.ceil(dates.length / 8));
    dates.forEach(function (d, i) { if ((i % step === 0 && (i === dates.length - 1 || dates.length - 1 - i >= step / 2)) || i === dates.length - 1) s.appendChild(svgEl('text', { x: x(i), y: H - 8, class: 'axis mid' }, fmtDay(d, { day: 'numeric', month: 'short' }))); });
    var tip = el('div', null, 'chart-tip'); tip.hidden = true;
    shown.forEach(function (r) {
      var col = kidColour(r.child), pts = [];
      r.st.days.forEach(function (day, i) { if (!day.future) pts.push([x(i), y(day.sc.total), day, i]); });
      var smooth = dates.length > 14;
      if (pts.length > 1) s.appendChild(svgEl('polyline', { points: pts.map(function (p) { return p[0].toFixed(1) + ',' + p[1].toFixed(1); }).join(' '), class: smooth ? 'line faint' : 'line', stroke: col }));
      if (smooth && pts.length > 1) {
        var avg = pts.map(function (p, j) { var from = Math.max(0, j - 6), sum = 0; for (var q = from; q <= j; q++) sum += pts[q][2].sc.total; return p[0].toFixed(1) + ',' + y(sum / (j - from + 1)).toFixed(1); });
        s.appendChild(svgEl('polyline', { points: avg.join(' '), class: 'line', stroke: col }));
      }
      pts.forEach(function (p) {
        var label = kidName(r.child) + ', ' + fmtDay(p[2].date) + ': score ' + p[2].sc.total.toFixed(0) + ', ' + (p[2].sc.on + p[2].sc.qaza) + ' of 5 prayed';
        var dot = svgEl('circle', { cx: p[0], cy: p[1], r: dates.length > 45 ? 3 : dates.length > 14 ? 4 : 5, class: 'pt', fill: col, tabindex: '0', role: 'button', 'aria-label': label });
        dot.appendChild(svgEl('title', {}, label));
        var showTip = function () { tip.textContent = label; tip.hidden = false; var box = s.getBoundingClientRect(), half = (tip.offsetWidth || 160) / 2 + 4; tip.style.left = Math.min(Math.max(half, box.width - half), Math.max(half, p[0] * box.width / W)) + 'px'; tip.style.top = (p[1] * box.height / H) + 'px'; };
        dot.addEventListener('mouseenter', showTip); dot.addEventListener('focus', showTip);
        dot.addEventListener('mouseleave', function () { tip.hidden = true; }); dot.addEventListener('blur', function () { tip.hidden = true; });
        var pick = function () { dash.sel = { childId: r.child.id, date: p[2].date }; showDay(r.child.id, p[2].date); };
        dot.addEventListener('click', pick); dot.addEventListener('keydown', function (e) { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pick(); } });
        s.appendChild(dot);
      });
    });
    wrap.appendChild(s); wrap.appendChild(tip);
    return wrap;
  }
  function prayerBars(shown) {
    var box = el('div', null, 'pbars');
    shown.forEach(function (r) {
      var group = el('div', null, 'pbar-group'); if (shown.length > 1) group.appendChild(el('h4', kidName(r.child)));
      fardNames.forEach(function (k) {
        var p = r.st.perPrayer[k], tot = p.total || 1, on = p.on * 100 / tot, qz = p.qaza * 100 / tot;
        var row = el('div', null, 'pbar-row'); row.appendChild(el('span', prayerLabels[k], 'pbar-name'));
        var s = svgEl('svg', { viewBox: '0 0 100 10', preserveAspectRatio: 'none', class: 'pbar', role: 'img', 'aria-label': prayerLabels[k] + ': ' + Math.round(on) + ' percent on time, ' + Math.round(qz) + ' percent made up' });
        s.appendChild(svgEl('rect', { x: 0, y: 0, width: 100, height: 10, class: 'pbar-bg' }));
        s.appendChild(svgEl('rect', { x: 0, y: 0, width: on.toFixed(2), height: 10, class: 'pbar-on' }));
        s.appendChild(svgEl('rect', { x: on.toFixed(2), y: 0, width: qz.toFixed(2), height: 10, class: 'pbar-qz' }));
        row.appendChild(s); row.appendChild(el('span', Math.round(on + qz) + '%', 'pbar-val'));
        group.appendChild(row);
      });
      box.appendChild(group);
    });
    return box;
  }
  function daySheet(r, dates, D) {
    var wrap = el('div', null, 'sheet'); wrap.appendChild(el('h4', kidName(r.child)));
    var t = el('table', null, 'sheet-table'), head = el('tr'), cols = el('colgroup');
    ['c-day', 'c-p', 'c-p', 'c-p', 'c-p', 'c-p', 'c-n', 'c-n', 'c-s'].forEach(function (c) { cols.appendChild(el('col', null, c)); }); t.appendChild(cols);
    ['Day', 'F', 'Z', 'A', 'M', 'I', 'Sunnah', 'Nafl', 'Score'].forEach(function (h) { head.appendChild(el('th', h)); });
    var thead = el('thead'); thead.appendChild(head); t.appendChild(thead);
    var tb = el('tbody');
    r.st.days.slice().reverse().forEach(function (day) {
      if (day.future) return;
      var tr = el('tr', null, 'sheet-row'); tr.tabIndex = 0; tr.dataset.child = r.child.id; tr.dataset.date = day.date;
      if (dash.sel && dash.sel.childId === r.child.id && dash.sel.date === day.date) tr.classList.add('picked');
      tr.appendChild(el('td', day.date === D.today ? 'Today' : fmtDay(day.date)));
      fardNames.forEach(function (k) { var it = day.log[k] || {}, v = it.fard === 'on-time' ? (it.loggedLate ? 'late' : 'on-time') : it.fard === 'qaza' ? 'qaza' : 'none'; var td = el('td'); var d = el('i', null, 'pdot ' + v); var statusText = prayerLabels[k] + ': ' + (v === 'none' ? 'not marked' : v === 'qaza' ? 'made up' : v === 'late' ? 'on time, marked later' : 'on time'); d.title = statusText; d.setAttribute('role', 'img'); d.setAttribute('aria-label', statusText); td.appendChild(d); tr.appendChild(td); });
      tr.appendChild(el('td', String(day.sc.sunnah))); tr.appendChild(el('td', String(day.sc.nafl)));
      var sc = el('td', day.sc.total.toFixed(0), 'score-cell ' + (day.sc.total >= 80 ? 'hi' : day.sc.total >= 50 ? 'mid' : 'lo')); tr.appendChild(sc);
      var pick = function () { dash.sel = { childId: r.child.id, date: day.date }; showDay(r.child.id, day.date); };
      tr.onclick = pick; tr.onkeydown = function (e) { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); pick(); } };
      tb.appendChild(tr);
    });
    t.appendChild(tb); wrap.appendChild(t);
    return wrap;
  }
  function showDay(childId, date) {
    var D = dash.data; if (!D) return;
    var r = D.rows.filter(function (x) { return x.child.id === childId; })[0]; if (!r) return;
    var old = $('dashDay'); if (old) old.remove();
    document.querySelectorAll('.sheet-row.picked').forEach(function (x) { x.classList.remove('picked'); });
    var log = r.logs[date] || {}, sc = scoreLine(log, D.f.weights), panel = el('section', null, 'dash-panel day-panel'); panel.id = 'dashDay';
    var head = el('div', null, 'kid-head'); head.appendChild(childThumb(r.child)); var who = el('div'); who.appendChild(el('strong', kidName(r.child))); who.appendChild(el('span', fmtDay(date, { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' }), 'muted')); head.appendChild(who);
    head.appendChild(btn('Close', function () { dash.sel = null; panel.remove(); }, true)); panel.appendChild(head);
    var chips = el('div', null, 'prayer-chips');
    fardNames.forEach(function (k) { var it = log[k] || {}, v = it.fard || 'not-prayed'; var cap = v === 'on-time' ? 'on time' : v === 'qaza' ? 'made up' : 'not marked'; if (it.loggedLate && v === 'on-time') cap += ', marked later'; chips.appendChild(el('span', prayerLabels[k] + ': ' + cap, 'prayer-chip ' + v + (it.loggedLate ? ' late' : ''))); });
    panel.appendChild(chips);
    var extras = [];
    sunnahItems.forEach(function (x) { if ((log[x[0]] || {}).sunnah) extras.push('Sunnah ' + x[1]); });
    naflItems.forEach(function (x) { var n = Number((log[x[0]] || {}).nafl || 0); if (n) extras.push(x[1] + ' x ' + n); });
    panel.appendChild(el('p', extras.length ? extras.join(', ') : 'No Sunnah or Nafl marked.', 'help'));
    panel.appendChild(el('p', 'Score ' + sc.total.toFixed(0) + ' out of 100 · Stars ' + (sc.on + sc.qaza + sc.sunnah + sc.nafl)));
    if (perm === 'edit') panel.appendChild(btn('Correct this day', function () { editDay(panel, r.child, date, log, function () { msg('Saved.'); renderTracker(); }); }, true));
    var anchor = document.querySelector('.dash-cards');
    if (anchor) anchor.after(panel); else $('trackerDash').appendChild(panel);
    panel.scrollIntoView({ behavior: 'smooth', block: 'nearest' });
    document.querySelectorAll('.sheet-row').forEach(function (tr) { if (tr.dataset.child === childId && tr.dataset.date === date) tr.classList.add('picked'); });
  }
  function downloadCsv(rows, dates) {
    var lines = [['Child', 'Date', 'Fajr', 'Zuhr', 'Asr', 'Maghrib', 'Isha', 'Sunnah', 'Nafl', 'Score'].join(',')];
    var safe = function (v) { v = String(v); if (/^[=+\-@]/.test(v)) v = "'" + v; return '"' + v.replace(/"/g, '""') + '"'; };
    rows.forEach(function (r) { dates.forEach(function (d) { if (d > dash.data.today) return; var log = r.logs[d] || {}, sc = scoreLine(log, dash.data.f.weights); lines.push([safe(kidName(r.child)), d].concat(fardNames.map(function (k) { var it = log[k] || {}; return it.fard === 'on-time' ? (it.loggedLate ? 'on time (marked later)' : 'on time') : it.fard === 'qaza' ? 'qaza' : 'not marked'; })).concat([sc.sunnah, sc.nafl, sc.total.toFixed(0)]).join(',')); }); });
    var a = document.createElement('a'); a.href = URL.createObjectURL(new Blob([lines.join('\n')], { type: 'text/csv' })); a.download = 'prayer-tracker-' + dates[0] + '-to-' + dates[dates.length - 1] + '.csv';
    document.body.appendChild(a); a.click(); setTimeout(function () { URL.revokeObjectURL(a.href); a.remove(); }, 1000);
  }
  function editDay(container, child, date, existing, done) {
    var prev = container.querySelector('.day-edit-form'); if (prev) prev.remove();
    var form = el('div', null, 'adm-row day-edit-form'), values = {};
    fardNames.forEach(function (k) { var label = el('label', prayerLabels[k] + ' '); var sel = prayerSelect((existing[k] || {}).fard || 'missed', [['missed', 'Not prayed'], ['on-time', 'On time'], ['qaza', 'Qaza']]); values[k] = sel; label.appendChild(sel); form.appendChild(label); });
    sunnahItems.forEach(function (x) { var label = el('label', 'Sunnah ' + x[1] + ' '); var sel = prayerSelect((existing[x[0]] || {}).sunnah ? 'done' : 'not-done', [['not-done', 'Not prayed'], ['done', 'Prayed']]); values[x[0]] = sel; label.appendChild(sel); form.appendChild(label); });
    naflItems.forEach(function (x) { var label = el('label', 'Nafl ' + x[1] + ' '); var input = document.createElement('input'); input.type = 'number'; input.min = '0'; input.max = '99'; input.value = (existing[x[0]] || {}).nafl || 0; values[x[0]] = input; label.appendChild(input); form.appendChild(label); });
    form.appendChild(btn('Save corrections', function () {
      Object.keys(values).reduce(function (task, key) { var raw = values[key].type === 'number' ? String(Math.max(0, Math.min(99, Math.trunc(Number(values[key].value) || 0)))) : values[key].value; return task.then(function () { return famApi('PUT', '/log', { child: child.id, date: date, prayer: key, value: raw, mutationId: 'admin-' + Date.now() + '-' + key }); }); }, Promise.resolve()).then(done).catch(function (e) { msg(e.message, true); });
    }));
    container.appendChild(form);
  }
  function screenUrl(id) { return location.origin + '/display/' + (id === 'main' ? '' : '?site=' + id); }
  function permSelect(val) {
    var sel = document.createElement('select');
    [['', 'No access'], ['view', 'View'], ['edit', 'Edit']].forEach(function (o) { var op = el('option', o[1]); op.value = o[0]; sel.appendChild(op); });
    sel.value = val || ''; return sel;
  }
  function refreshMe() { return api('GET', 'me').then(function (j) { me = j; var keep = site; var sel = $('siteSel'); sel.textContent = ''; (me.sites || []).forEach(function (x) { var o = el('option', x.name); o.value = x.id; sel.appendChild(o); }); sel.value = keep; if (sel.value !== keep) { site = 'main'; sel.value = 'main'; loadSite(); } }); }
  function renderAdmin() {
    if (!me || !me.main) return;
    Promise.all([api('GET', 'sites'), api('GET', 'users')]).then(function (r) {
      var sites = r[0].sites || [], users = r[1].users || [];
      var sl = $('siteList'); sl.textContent = '';
      sites.forEach(function (x) {
        var row = el('div', null, 'adm-row');
        row.appendChild(el('b', x.name)); row.appendChild(el('span', x.id, 'help'));
        var link = el('a', screenUrl(x.id)); link.href = screenUrl(x.id); link.target = '_blank'; link.rel = 'noopener';
        var p1 = el('p', 'Screen link: '); p1.appendChild(link); row.appendChild(p1);
        var p2 = el('p', 'Linux screen command: '); p2.appendChild(el('code', 'curl -fsSL https://raw.githubusercontent.com/samadfm/salah-screen/main/install/install-linux.sh | sudo bash -s -- --screen "' + screenUrl(x.id) + '"')); row.appendChild(p2);
        var b = el('div', null, 'row-btns');
        b.appendChild(btn('Rename', function () { var n = prompt('New name for ' + x.name, x.name); if (!n) return; api('PUT', 'sites/' + x.id, { name: n }).then(function () { renderAdmin(); refreshMe(); }).catch(function (e) { msg(e.message, true); }); }, true));
        if (x.id !== 'main') b.appendChild(btn('Delete', function () { if (!confirm('Delete ' + x.name + ' and all its settings? Screens showing it will keep their last copy until restarted.')) return; api('DELETE', 'sites/' + x.id).then(function () { renderAdmin(); refreshMe(); }).catch(function (e) { msg(e.message, true); }); }, true));
        row.appendChild(b); sl.appendChild(row);
      });
      var ul = $('userList'); ul.textContent = '';
      if (!users.length) ul.appendChild(el('p', 'No other admins yet.', 'help'));
      users.forEach(function (u) {
        var row = el('div', null, 'adm-row'), sels = {};
        row.appendChild(el('b', u.name));
        var g = el('div', null, 'grid3');
        sites.forEach(function (x) { var l = el('label', x.name + ' '); sels[x.id] = permSelect(u.sites && u.sites[x.id]); l.appendChild(sels[x.id]); g.appendChild(l); });
        row.appendChild(g);
        var pw = document.createElement('input'); pw.type = 'password'; pw.placeholder = 'New password (leave empty to keep)'; pw.autocomplete = 'new-password';
        var pl = el('label', 'Password '); pl.appendChild(pw); row.appendChild(pl);
        var b = el('div', null, 'row-btns');
        b.appendChild(btn('Save', function () {
          var perms = {}; Object.keys(sels).forEach(function (k) { if (sels[k].value) perms[k] = sels[k].value; });
          api('POST', 'users', { name: u.name, password: pw.value, sites: perms }).then(function () { msg('Admin ' + u.name + ' saved.'); renderAdmin(); }).catch(function (e) { msg(e.message, true); });
        }));
        b.appendChild(btn('Delete', function () { if (!confirm('Delete admin ' + u.name + '?')) return; api('DELETE', 'users/' + encodeURIComponent(u.name)).then(function () { renderAdmin(); }).catch(function (e) { msg(e.message, true); }); }, true));
        row.appendChild(b); ul.appendChild(row);
      });
      var ns = $('newUserSites'); ns.textContent = '';
      sites.forEach(function (x) { var l = el('label', x.name + ' '); var sel = permSelect(''); sel.dataset.site = x.id; l.appendChild(sel); ns.appendChild(l); });
    }).catch(function (e) { msg(e.message, true); });
    if (familyAccountsEnabled) api('GET', 'families').then(function (r) {
      var list = $('familyList'); list.textContent = '';
      (r.families || []).forEach(function (f) {
        var row = el('div', null, 'adm-row');
        row.appendChild(el('b', f.email));
        row.appendChild(el('p', (f.childCount || 0) + ' children · last activity ' + (f.lastActivity ? new Date(f.lastActivity).toLocaleString() : 'not recorded')));
        var actions = el('div', null, 'row-btns');
        actions.appendChild(btn('Reset parent password', function () {
          if (!confirm('Reset the password for ' + f.email + '? This signs out all family devices.')) return;
          api('POST', 'families/' + encodeURIComponent(f.id) + '/reset-password', {}).then(function (v) { alert('One time temporary password for ' + f.email + ': ' + v.temporaryPassword); }).catch(function (e) { msg(e.message, true); });
        }));
        actions.appendChild(btn('Delete family', function () {
          if (!confirm('Permanently delete ' + f.email + ', all child profiles and prayer history?')) return;
          api('DELETE', 'family/' + encodeURIComponent(f.id)).then(renderAdmin).catch(function (e) { msg(e.message, true); });
        }, true));
        row.appendChild(actions); list.appendChild(row);
      });
      if (!(r.families || []).length) list.appendChild(el('p', 'No families have been created.', 'help'));
    }).catch(function (e) { msg(e.message, true); });
  }
  $('addSiteBtn').onclick = function () {
    var n = $('newSiteName').value.trim(); if (!n) return;
    api('POST', 'sites', { name: n }).then(function (j) { $('newSiteName').value = ''; msg('Site added. Pick it at the top of the page to set its location and times.'); renderAdmin(); refreshMe(); }).catch(function (e) { msg(e.message, true); });
  };
  $('addUserBtn').onclick = function () {
    var perms = {};
    Array.prototype.forEach.call($('newUserSites').querySelectorAll('select'), function (sel) { if (sel.value) perms[sel.dataset.site] = sel.value; });
    api('POST', 'users', { name: $('newUser').value, password: $('newUserPw').value, sites: perms }).then(function () { $('newUser').value = ''; $('newUserPw').value = ''; msg('Admin added.'); renderAdmin(); }).catch(function (e) { msg(e.message, true); });
  };

  /* ---------- tabs ---------- */
  $('tabs').addEventListener('click', function (e) {
    var t = e.target.dataset.tab; if (!t) return;
    Array.prototype.forEach.call(document.querySelectorAll('#tabs button'), function (b) { var active = b.dataset.tab === t; b.classList.toggle('on', active); if (active) b.setAttribute('aria-current', 'page'); else b.removeAttribute('aria-current'); });
    Array.prototype.forEach.call(document.querySelectorAll('section.tab'), function (s) { s.hidden = s.dataset.tab !== t; });
    $('currentSection').textContent = e.target.textContent;
    $('tabs').classList.remove('menu-open');
    $('sectionMenuBtn').setAttribute('aria-expanded', 'false');
    window.scrollTo(0, 0);
    document.body.classList.toggle('tab-wide', t === 'tracker');
    if (window.innerWidth < 900) { var heading = document.querySelector('section.tab[data-tab="' + t + '"] h1, section.tab[data-tab="' + t + '"] h2'); if (heading) { heading.setAttribute('tabindex', '-1'); heading.focus(); } }
    if (t === 'times') { read(); preview(); }
    if (t === 'sites' || (t === 'families' && familyAccountsEnabled)) renderAdmin();
    if (t === 'family') renderHomeFamily();
    if (t === 'tracker') renderTracker();
  });
  $('sectionMenuBtn').onclick = function () {
    var open = $('tabs').classList.toggle('menu-open');
    this.setAttribute('aria-expanded', String(open));
  };
  function setSidebarOffset() { document.documentElement.style.setProperty('--admin-header-height', $('bar').getBoundingClientRect().height + 'px'); }
  window.addEventListener('resize', setSidebarOffset); if (window.ResizeObserver) new ResizeObserver(setSidebarOffset).observe($('bar')); setSidebarOffset();
  document.addEventListener('click', function (e) {
    if (window.innerWidth < 900 && $('tabs').classList.contains('menu-open') && !e.target.closest('#tabs') && !e.target.closest('#sectionMenuBtn')) {
      $('tabs').classList.remove('menu-open'); $('sectionMenuBtn').setAttribute('aria-expanded', 'false');
    }
  });
  document.addEventListener('keydown', function (e) {
    if (e.key === 'Escape' && $('tabs').classList.contains('menu-open')) {
      $('tabs').classList.remove('menu-open'); $('sectionMenuBtn').setAttribute('aria-expanded', 'false'); $('sectionMenuBtn').focus();
    }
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
      iq.insertAdjacentHTML('beforeend', '<div class="iq-row"><b>' + k + '</b><select aria-label="' + k + ' Iqamah mode" data-path="iqamah.' + k + '.type"><option value="offset">minutes after Adhan</option><option value="fixed">fixed time</option></select><input aria-label="' + k + ' Iqamah time" data-path="iqamah.' + k + '.value" placeholder="15 or 13:30"></div>');
    });
    var tz = $('tzList');
    if (!tz.children.length && Intl.supportedValuesOf) Intl.supportedValuesOf('timeZone').forEach(function (z) { var o = document.createElement('option'); o.value = z; tz.appendChild(o); });
  }

  function fields() { return document.querySelectorAll('#appView [data-path]'); }
  var loaded = false;
  function fill() {
    loaded = true;
    if (!cfg.location.tz) { try { cfg.location.tz = Intl.DateTimeFormat().resolvedOptions().timeZone || ''; } catch (e) { } }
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
    if (!f || !f.contentWindow || !loaded) return; // never read empty fields before the settings are loaded
    try { read(); } catch (e) { return; }
    f.contentWindow.postMessage({ type: 'salah-preview', cfg: JSON.parse(JSON.stringify(cfg)) }, location.origin);
  }
  function scaleLive() { var w = $('liveWrap'); $('liveFrame').style.transform = 'scale(' + (w.clientWidth / 1280) + ')'; }
  function queueLive() { clearTimeout(liveT); liveT = setTimeout(sendLive, 300); }
  $('appView').addEventListener('input', queueLive);
  $('appView').addEventListener('change', queueLive);
  window.addEventListener('resize', scaleLive);
  window.addEventListener('message', function (ev) { if (ev.origin === location.origin && ev.data && ev.data.type === 'salah-preview-ready') { scaleLive(); sendLive(); } });
  $('liveToggle').onclick = function () { var box = document.querySelector('.live'), open = box.classList.toggle('preview-open'); this.textContent = open ? 'Hide preview' : 'Show preview'; this.setAttribute('aria-expanded', String(open)); if (open) { scaleLive(); sendLive(); } };

  /* ---------- save ---------- */
  $('saveBtn').onclick = function () {
    read();
    if (!M.validTimeZone(cfg.location.tz)) {
      msg('Enter a valid IANA time zone such as Pacific/Auckland or Europe/London.', true);
      return;
    }
    if (Number(cfg.location.lat) === 0 && Number(cfg.location.lon) === 0) {
      msg('Set the location of this site first in the Location tab, so the prayer times are right.', true);
      return;
    }
    if (!isFinite(cfg.location.lat) || cfg.location.lat < -90 || cfg.location.lat > 90 || !isFinite(cfg.location.lon) || cfg.location.lon < -180 || cfg.location.lon > 180) {
      msg('Latitude must be between -90 and 90, and longitude between -180 and 180.', true);
      return;
    }
    if (serverMode && perm !== 'edit') { msg('View only: you cannot save changes to this site.', true); return; }
    var p = serverMode ? api('PUT', 'config' + siteQ(), cfg) : Promise.resolve(M.writeLocal(cfg));
    p.then(function () {
      var home = cfg.site.mode !== 'masjid';
      $('familyTabBtn').hidden = !home; $('trackerTabBtn').hidden = !home;
      msg('Saved. The screen updates within 1 minute.'); preview();
    }).catch(function (e) { msg(e.message, true); if (/log in/.test(e.message)) showAuth('login'); });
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
      var s = M.schedule(cfg, new Date());
      var preview = $('preview'); preview.textContent = '';
      var table = document.createElement('table'), head = document.createElement('tr');
      ['Prayer', 'Starts', 'Ends', 'Iqamah'].forEach(function (label) { var th = document.createElement('th'); th.textContent = label; head.appendChild(th); });
      table.appendChild(head);
      s.rows.forEach(function (r) { var tr = document.createElement('tr'); [r.key, M.fmtTime(r.start, cfg), M.fmtTime(r.end, cfg), M.fmtTime(r.iqamah, cfg)].forEach(function (value) { var td = document.createElement('td'); td.textContent = value; tr.appendChild(td); }); table.appendChild(tr); });
      preview.appendChild(table);
      var source = document.createElement('p'); source.className = 'help'; source.textContent = 'Source: ' + (s.source === 'timetable' ? 'your timetable' : 'calculation') + '. Sunrise ' + M.fmtTime(s.sunrise, cfg) + '.'; preview.appendChild(source);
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
    return scaleUploadImage(file).then(function (scaled) {
    if (serverMode) {
      var fd = new FormData(); fd.append('file', scaled);
      return fetch('../api/upload', { method: 'POST', headers: { 'X-Salah-Screen': '1' }, body: fd }).then(function (r) { return r.json().then(function (j) { if (!r.ok) throw new Error(j.error); return j.url; }); });
    }
    return new Promise(function (res, rej) { // browser only: shrink and keep as data URL
      var img = new Image(), url = URL.createObjectURL(scaled);
      img.onload = function () {
        var s = Math.min(1, 2560 / Math.max(img.width, img.height)), c = document.createElement('canvas');
        c.width = Math.round(img.width * s); c.height = Math.round(img.height * s);
        c.getContext('2d').drawImage(img, 0, 0, c.width, c.height); URL.revokeObjectURL(url);
        res(c.toDataURL('image/jpeg', 0.85));
      };
      img.onerror = function () { URL.revokeObjectURL(url); rej(new Error('Could not read that image')); };
      img.src = url;
    }); });
  }
  function scaleUploadImage(file) {
    return new Promise(function (resolve, reject) {
      var image = new Image(), url = URL.createObjectURL(file);
      image.onload = function () {
        URL.revokeObjectURL(url);
        var longest = Math.max(image.naturalWidth, image.naturalHeight);
        if (longest <= 2560) { resolve(file); return; }
        var scale = 2560 / longest, canvas = document.createElement('canvas');
        canvas.width = Math.round(image.naturalWidth * scale); canvas.height = Math.round(image.naturalHeight * scale);
        canvas.getContext('2d').drawImage(image, 0, 0, canvas.width, canvas.height);
        canvas.toBlob(function (blob) { if (!blob) { reject(new Error('Could not resize that image')); return; } resolve(new File([blob], file.name.replace(/\.[^.]+$/, '.jpg'), { type: 'image/jpeg' })); }, 'image/jpeg', 0.9);
      };
      image.onerror = function () { URL.revokeObjectURL(url); reject(new Error('Could not read that image')); };
      image.src = url;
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
      var isImg = s.type === 'image' || s.type === 'image-text', hasText = s.type !== 'image';
      q('.slide-preview').classList.add(isImg ? (hasText ? 'preview-image-text' : 'preview-image') : 'preview-text');
      q('.s-kind').textContent = s.type === 'image-text' ? 'Image with text slide' : isImg ? 'Image slide' : 'Text slide';
      Array.prototype.forEach.call(n.querySelectorAll('.only-text'), function (x) { x.hidden = !hasText; });
      Array.prototype.forEach.call(n.querySelectorAll('.only-image'), function (x) { x.hidden = !isImg; });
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
      function updateSlidePreview() {
        q('.sp-title').textContent = s.title || ''; q('.sp-body').textContent = s.body || ''; q('.sp-source').textContent = s.source || '';
        q('.sp-img').style.backgroundImage = M.safeImg(s.image) ? 'url("' + M.safeImg(s.image).replace(/"/g, '') + '")' : '';
        q('.sp-img').hidden = !isImg || !M.safeImg(s.image);
        q('.sp-body').dir = 'auto';
      }
      ['.s-title','.s-body','.s-source'].forEach(function (selector) { q(selector).addEventListener('input', updateSlidePreview); });
      updateSlidePreview();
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
  $('addImageText').onclick = function () { addSlide('image-text'); };

  /* ---------- backup and password ---------- */
  $('exportBtn').onclick = function () {
    read();
    var a = document.createElement('a');
    var objectUrl = URL.createObjectURL(new Blob([JSON.stringify(cfg, null, 2)], { type: 'application/json' }));
    a.href = objectUrl; a.download = 'salah-screen-settings.json'; a.click(); setTimeout(function () { URL.revokeObjectURL(objectUrl); }, 1000);
  };
  $('importFile').onchange = function () {
    var f = this.files[0]; if (!f) return;
    f.text().then(function (t) { cfg = M.withDefaults(JSON.parse(t)); fill(); renderSlides(); preview(); msg('Settings loaded. Press Save to apply them.'); }).catch(function () { msg('That file is not a settings backup', true); });
  };
  $('pwBtn').onclick = function () {
    api('POST', 'password', { password: $('curPw').value, newPassword: $('newPw').value })
      .then(function () { $('curPw').value = $('newPw').value = ''; msg('Password changed.'); }).catch(function (e) { msg(e.message, true); });
  };
  $('familySignup').onchange = function () {
    api('PUT', 'family/signup', { enabled: this.checked }).then(function () { msg('Family sign up setting saved.'); }).catch(function (e) { this.checked = !this.checked; msg(e.message, true); }.bind(this));
  };
  $('separateFamilyAccounts').onchange = function () {
    api('PUT','security/family-accounts',{enabled:this.checked}).then(function(){familyAccountsEnabled=this.checked;$('familiesTabBtn').hidden=!familyAccountsEnabled;$('familySignup').parentElement.hidden=!familyAccountsEnabled;$('familyAdminControls').hidden=!familyAccountsEnabled;msg('Separate family accounts setting saved.');}).catch(function(e){this.checked=!this.checked;msg(e.message,true);}.bind(this));
  };
  $('createFamilyBtn').onclick = function () {
    api('POST','family',{email:$('familyEmail').value,password:$('familyPassword').value}).then(function(j){$('familyPassword').value='';$('familyCreateResult').textContent='Family created. Family code: '+j.code;}).catch(function(e){$('familyCreateResult').textContent=e.message;});
  };
})();
