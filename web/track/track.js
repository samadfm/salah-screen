'use strict';
/* Child prayer tracker. All text from the server is inserted with textContent. */
(function () {
  var M = window.SalahScreen;
  var site = new URLSearchParams(location.search).get('site') || 'main';
  var FARD = ['fajr', 'zuhr', 'asr', 'maghrib', 'isha'];
  var FARD_NAMES = { fajr: 'Fajr', zuhr: 'Zuhr', asr: 'Asr', maghrib: 'Maghrib', isha: 'Isha' };
  // The prayer time engine calls Zuhr "dhuhr". Using the wrong key here made Zuhr look as if it had not started.
  var SCHEDULE_KEY = { fajr: 'fajr', zuhr: 'dhuhr', asr: 'asr', maghrib: 'maghrib', isha: 'isha' };
  var SUNNAH = {
    fajr: [{ key: 'sunnah-fajr', label: 'Sunnah 2 before' }],
    zuhr: [{ key: 'sunnah-zuhr', label: 'Sunnah 4 before' }, { key: 'sunnah-zuhr-after', label: 'Sunnah 2 after' }],
    asr: [{ key: 'sunnah-asr', label: 'Sunnah 4 before (optional)' }],
    maghrib: [{ key: 'sunnah-maghrib', label: 'Sunnah 2 after' }],
    isha: [{ key: 'sunnah-isha', label: 'Sunnah 2 after' }, { key: 'sunnah-witr', label: 'Witr (after Isha)' }]
  };
  var NAFL = [
    { key: 'nafl-tahajjud', label: 'Tahajjud' }, { key: 'nafl-ishraq', label: 'Ishraq' }, { key: 'nafl-duha', label: 'Duha (Chasht)' },
    { key: 'nafl-awwabin', label: 'Awwabin' }, { key: 'nafl-other', label: 'Other nafl' }
  ];
  var ROUTES = ['today', 'history', 'profile'];
  var queueKey = 'salah.track.queue.' + site, childKey = 'salah.track.child.' + site, helpKey = 'salah.track.helpSeen.' + site;

  var child = null, logs = {}, cfg = null, dayScore = null, dayOffset = 0, historyDays = 30, syncing = null;
  var helpPending = false, profileMessage = { text: '', ok: true }, boundsCache = {};

  function $(id) { return document.getElementById(id); }
  function h(tag, cls, text) { var e = document.createElement(tag); if (cls) e.className = cls; if (text != null) e.textContent = text; return e; }
  function clear(node) { node.textContent = ''; return node; }

  function api(method, path, data) {
    return fetch('/api/' + path, {
      method: method, credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Salah-Screen': '1' },
      body: data === undefined ? undefined : JSON.stringify(data)
    }).then(function (r) {
      return r.json().catch(function () { return {}; }).then(function (j) {
        if (!r.ok) { var err = new Error(j.error || 'Could not complete that request'); err.status = r.status; throw err; }
        return j;
      });
    });
  }

  /* ---------- dates and prayer times ---------- */
  function siteDate(offset) {
    var p = M.zoneParts(new Date(), cfg && cfg.location && cfg.location.tz);
    return new Date(Date.UTC(p.y, p.m - 1, p.d + offset)).toISOString().slice(0, 10);
  }
  function bounds(prayer, date) {
    var cacheKey = prayer + '|' + date;
    if (boundsCache[cacheKey]) return boundsCache[cacheKey];
    var out = { start: null, end: null };
    try {
      var parts = date.split('-').map(Number);
      var noon = M.zonedToUtc(parts[0], parts[1], parts[2], 12, 0, cfg.location.tz);
      var row = M.schedule(cfg, noon).rows.filter(function (x) { return x.key === SCHEDULE_KEY[prayer]; })[0];
      if (row) { out.start = row.start || null; out.end = row.end || null; }
    } catch (e) { /* settings not loaded yet: bounds stay unknown and nothing is blocked */ }
    if (out.start || out.end) boundsCache[cacheKey] = out;
    return out;
  }
  // Same rule as the server: before the start, open, or ended.
  function prayerState(prayer, date, at) {
    var b = bounds(prayer, date);
    at = at || new Date();
    if (b.start && at < b.start) return 'not-started';
    if (b.end && at > b.end) return 'ended';
    return 'open';
  }
  function clock(date) { return date ? M.fmtTime(date, cfg) : '--'; }

  /* ---------- offline queue ---------- */
  function queue() { try { return JSON.parse(localStorage.getItem(queueKey) || '[]'); } catch (e) { return []; } }
  function saveQueue(q) { try { localStorage.setItem(queueKey, JSON.stringify(q)); } catch (e) { } }
  function cacheKey() { return 'salah.track.logs.' + site + '.' + (child && child.id || ''); }
  function removeFromQueue(item) { saveQueue(queue().filter(function (x) { return x.mutationId !== item.mutationId; })); }

  function sync() {
    if (syncing) return syncing;
    syncing = queue().reduce(function (p, item) {
      return p.then(function () {
        item.site = item.site || site;
        return api('POST', 'track/log', item).then(function () { removeFromQueue(item); }, function (err) {
          // The server understood the entry and refused it (for example a prayer that has not started): drop it so it cannot block the rest.
          if (err.status >= 400 && err.status < 500 && err.status !== 401) { removeFromQueue(item); return; }
          throw err;
        });
      });
    }, Promise.resolve()).then(function () {
      return api('GET', 'track/logs');
    }).then(function (x) {
      logs = x.logs || {};
      try { localStorage.setItem(cacheKey(), JSON.stringify(logs)); } catch (e) { }
      return loadScore();
    }).then(function () { syncing = null; }, function (err) {
      syncing = null;
      if (err.status === 401) { showLogin(); return; }
      render();
    });
    return syncing;
  }
  function loadScore() {
    return api('GET', 'track/score?date=' + siteDate(dayOffset)).then(function (x) { dayScore = x; child.streak = x.streak; render(); }).catch(function (err) {
      if (err.status === 401) { showLogin(); return; }
      render();
    });
  }

  /* ---------- reading the logs ---------- */
  function visibleDay(date) {
    var out = Object.assign({}, logs[date] || {});
    queue().forEach(function (item) {
      if (item.date !== date) return;
      if (item.prayer.indexOf('sunnah-') === 0) out[item.prayer] = { sunnah: item.value === 'done' };
      else if (item.prayer.indexOf('nafl-') === 0) out[item.prayer] = { nafl: Number(item.value) || 0 };
      else out[item.prayer] = { fard: item.value, loggedLate: item.value === 'on-time' && prayerState(item.prayer, date, new Date(item.loggedAt)) === 'ended' };
    });
    return out;
  }
  function fardOf(day, k) { return day[k] && day[k].fard || ''; }
  function sunnahCount(day) { return Object.keys(day).filter(function (k) { return k.indexOf('sunnah-') === 0 && day[k].sunnah; }).length; }
  function naflCount(day) { return Object.keys(day).reduce(function (n, k) { return k.indexOf('nafl-') === 0 ? n + (day[k].nafl || 0) : n; }, 0); }
  function fardPrayed(day) { return FARD.filter(function (k) { var v = fardOf(day, k); return v === 'on-time' || v === 'qaza'; }).length; }
  // A star for every prayer logged: Fard, Sunnah and each Nafl.
  function starsFor(day) { return fardPrayed(day) + sunnahCount(day) + naflCount(day); }

  function add(prayer, value) {
    var date = siteDate(dayOffset);
    var entry = {
      date: date, site: site, prayer: prayer, value: String(value), loggedAt: new Date().toISOString(),
      mutationId: window.crypto && crypto.randomUUID ? crypto.randomUUID() : String(Date.now()) + '-' + Math.random()
    };
    if (FARD.indexOf(prayer) >= 0) {
      var b = bounds(prayer, date);
      entry.prayerStart = b.start ? b.start.toISOString() : '';
      entry.prayerEnd = b.end ? b.end.toISOString() : '';
    }
    var q = queue(); q.push(entry); saveQueue(q);
    render();
    if (navigator.onLine) sync();
  }

  /* ---------- screens ---------- */
  function displayName() { return child && (child.displayName || child.name) || ''; }
  function avatarNode(big) {
    if (child.avatar) {
      var img = h('img', 'avatar' + (big ? ' big' : ''));
      img.src = '/api/track/avatar?v=' + encodeURIComponent(child.avatar);
      img.alt = '';
      return img;
    }
    return h('div', 'avatar initial' + (big ? ' big' : ''), (displayName().charAt(0) || '?').toUpperCase());
  }
  function currentRoute() {
    var r = location.hash.replace('#', '');
    return ROUTES.indexOf(r) >= 0 ? r : 'today';
  }
  function render() {
    if (!child) return;
    $('loginCard').hidden = true;
    $('menuBtn').hidden = false;
    var route = currentRoute();
    ROUTES.forEach(function (r) { $(r).hidden = r !== route; });
    document.querySelectorAll('#menu [data-route]').forEach(function (b) { if (b.dataset.route === route) b.setAttribute('aria-current', 'page'); else b.removeAttribute('aria-current'); });
    if (route === 'history') renderHistory(); else if (route === 'profile') renderProfile(); else renderToday();
  }

  function renderToday() {
    var host = clear($('today')), date = siteDate(dayOffset), day = visibleDay(date);
    var hero = h('section', 'card hero');
    hero.appendChild(avatarNode(false));
    var text = h('div', 'hero-text');
    text.appendChild(h('h1', '', 'As-salamu alaykum, ' + displayName()));
    text.appendChild(h('p', 'progress', fardPrayed(day) + ' of 5 prayers prayed ' + (dayOffset === 0 ? 'today' : 'yesterday')));
    text.appendChild(h('p', '', 'Current streak: ' + (child.streak || 0) + ' days with all five Fard on time'));
    var stars = starsFor(day);
    text.appendChild(h('p', 'stars', stars ? 'Stars: ' + '\u2605'.repeat(Math.min(15, stars)) : 'Your first prayer of the day earns your first star.'));
    if (child.showScore) text.appendChild(h('p', 'score', (dayOffset === 0 ? 'Today' : 'Yesterday') + '\u2019s score: ' + (dayScore && dayScore.score ? dayScore.score.total : 0) + ' / 100'));
    text.appendChild(h('p', 'encourage', 'Every prayer is a fresh start.'));
    hero.appendChild(text);
    host.appendChild(hero);

    var nav = h('section', 'card choices');
    var prev = h('button', '', 'Yesterday'); prev.type = 'button'; prev.disabled = dayOffset === -1;
    prev.onclick = function () { dayOffset = -1; loadScore(); };
    var now = h('button', '', dayOffset === 0 ? 'Today' : 'Back to today'); now.type = 'button'; now.disabled = dayOffset === 0;
    now.onclick = function () { dayOffset = 0; loadScore(); };
    nav.appendChild(prev); nav.appendChild(now);
    host.appendChild(nav);

    var form = h('section', 'card');
    FARD.forEach(function (k) { form.appendChild(prayerBlock(k, date, day)); });
    if (helpPending) {
      form.appendChild(h('p', 'help', 'Tap On time if you prayed it in its time, or Make up (Qaza) if you prayed it later.'));
      try { localStorage.setItem(helpKey, '1'); } catch (e) { }
    }
    host.appendChild(form);

    var nafl = h('section', 'card');
    nafl.appendChild(h('h2', '', 'Nafl prayers today'));
    NAFL.forEach(function (n) { nafl.appendChild(naflRow(n, day)); });
    host.appendChild(nafl);

    if (queue().length) host.appendChild(h('p', 'note', 'Saved on this device. It will sync when you are online.'));
  }

  function prayerBlock(k, date, day) {
    var block = h('article', 'prayer'), b = bounds(k, date), state = prayerState(k, date), value = fardOf(day, k);
    var title = h('h2', '', FARD_NAMES[k]);
    if (b.start) title.appendChild(h('small', '', clock(b.start) + ' to ' + clock(b.end)));
    block.appendChild(title);
    var row = h('div', 'choices');
    if (state === 'not-started') {
      var wait = h('button', 'not-yet', 'Not yet'); wait.type = 'button'; wait.disabled = true;
      row.appendChild(wait); block.appendChild(row);
      block.appendChild(h('p', 'note', 'This prayer time has not started yet.'));
    } else {
      [['On time', 'on-time'], ['Make up (Qaza)', 'qaza'], ['Not prayed yet', 'missed']].forEach(function (x) {
        var btn = h('button', '', x[0]); btn.type = 'button';
        btn.setAttribute('aria-pressed', String(value === x[1]));
        btn.onclick = function () { add(k, x[1]); };
        row.appendChild(btn);
      });
      block.appendChild(row);
      if (state === 'ended') block.appendChild(h('p', 'note', 'This prayer time has ended. Choose On time only if you prayed it in its time.'));
      if (day[k] && day[k].loggedLate && value === 'on-time') block.appendChild(h('p', 'note late-flag', 'Logged later: your parent can see you added this after the time ended.'));
    }
    var items = SUNNAH[k] || [];
    if (items.length) {
      var sunnah = h('div', 'sunnah-row');
      items.forEach(function (item) {
        var done = !!(day[item.key] && day[item.key].sunnah);
        var btn = h('button', '', item.label); btn.type = 'button';
        btn.setAttribute('aria-pressed', String(done));
        btn.disabled = state === 'not-started';
        btn.onclick = function () { add(item.key, done ? 'not-done' : 'done'); };
        sunnah.appendChild(btn);
      });
      block.appendChild(sunnah);
    }
    return block;
  }

  function naflRow(n, day) {
    var count = day[n.key] && day[n.key].nafl || 0, row = h('div', 'nafl-row');
    row.appendChild(h('span', 'label', n.label));
    var minus = h('button', '', '\u2212'); minus.type = 'button'; minus.setAttribute('aria-label', 'One less ' + n.label); minus.disabled = count <= 0;
    minus.onclick = function () { add(n.key, Math.max(0, count - 1)); };
    var value = h('span', 'count', String(count));
    var plus = h('button', '', '+'); plus.type = 'button'; plus.setAttribute('aria-label', 'One more ' + n.label); plus.disabled = count >= 99;
    plus.onclick = function () { add(n.key, Math.min(99, count + 1)); };
    row.appendChild(minus); row.appendChild(value); row.appendChild(plus);
    return row;
  }

  /* ---------- My prayers: attendance view ---------- */
  function addDays(date, n) { var p = date.split('-').map(Number); return new Date(Date.UTC(p[0], p[1] - 1, p[2] + n)).toISOString().slice(0, 10); }
  function dayLabel(date) {
    return new Date(date + 'T12:00:00Z').toLocaleDateString('en-NZ', { weekday: 'short', day: 'numeric', month: 'short', timeZone: 'UTC' });
  }
  function hasAnyLog(day) { return Object.keys(day).some(function (k) { var l = day[k]; return l.fard || l.sunnah || l.nafl; }); }
  function cellFor(date, today, k, day) {
    var l = day[k], v = l && l.fard;
    if (v === 'on-time') return { cls: 'ontime', late: !!l.loggedLate, label: 'on time' + (l.loggedLate ? ', logged later' : '') };
    if (v === 'qaza') return { cls: 'qaza', label: 'made up' };
    if (v === 'missed') return { cls: 'missed', label: 'not prayed' };
    if (date < today || prayerState(k, date) === 'ended') return { cls: 'missed', label: 'not prayed' };
    return { cls: 'none', label: 'not due yet' };
  }
  function renderHistory() {
    var host = clear($('history')), today = siteDate(0);
    var card = h('section', 'card tight');
    card.appendChild(h('h1', '', 'My prayers'));
    var dates = Object.keys(logs).filter(function (d) { return hasAnyLog(visibleDay(d)); }).sort();
    queue().forEach(function (item) { if (dates.indexOf(item.date) < 0) dates.push(item.date); });
    dates.sort();
    if (!dates.length) {
      card.appendChild(h('p', '', 'Nothing logged yet. Your first prayer will start your record.'));
      host.appendChild(card);
      return;
    }
    var range = h('div', 'range');
    [[30, 'Last 30 days'], [90, '3 months']].forEach(function (x) {
      var b = h('button', '', x[1]); b.type = 'button'; b.setAttribute('aria-pressed', String(historyDays === x[0]));
      b.onclick = function () { historyDays = x[0]; renderHistory(); };
      range.appendChild(b);
    });
    card.appendChild(range);

    var first = dates[0], from = addDays(today, -(historyDays - 1));
    if (first > from) from = first;
    var rows = [], totals = { ontime: 0, qaza: 0, missed: 0, sunnah: 0, nafl: 0, stars: 0 };
    for (var d = today; d >= from; d = addDays(d, -1)) {
      var day = visibleDay(d), cells = FARD.map(function (k) { return cellFor(d, today, k, day); });
      cells.forEach(function (c) { if (c.cls === 'ontime') totals.ontime++; else if (c.cls === 'qaza') totals.qaza++; else if (c.cls === 'missed') totals.missed++; });
      var s = sunnahCount(day), n = naflCount(day), st = starsFor(day);
      totals.sunnah += s; totals.nafl += n; totals.stars += st;
      rows.push({ date: d, cells: cells, sunnah: s, nafl: n, stars: st });
    }
    var grid = h('div', 'totals');
    [['On time', totals.ontime], ['Made up', totals.qaza], ['Not prayed', totals.missed], ['Sunnah', totals.sunnah], ['Nafl', totals.nafl], ['Stars', totals.stars]].forEach(function (x) {
      var box = h('div'); box.appendChild(h('b', '', String(x[1]))); box.appendChild(h('span', '', x[0])); grid.appendChild(box);
    });
    card.appendChild(grid);

    var legend = h('div', 'legend');
    [['ontime', 'On time'], ['qaza', 'Made up'], ['missed', 'Not prayed'], ['ontime late', 'Logged later']].forEach(function (x) {
      var item = h('span'); item.appendChild(h('i', 'dot ' + x[0])); item.appendChild(document.createTextNode(x[1])); legend.appendChild(item);
    });
    card.appendChild(legend);

    var table = h('table', 'att'), head = h('tr');
    head.appendChild(h('th', '', 'Day'));
    FARD.forEach(function (k) { var th = h('th', 'f', FARD_NAMES[k].charAt(0)); th.title = FARD_NAMES[k]; th.setAttribute('aria-label', FARD_NAMES[k]); head.appendChild(th); });
    [['Sun', 'Sunnah'], ['Naf', 'Nafl'], ['\u2605', 'Stars']].forEach(function (x) { var th = h('th', 'n', x[0]); th.title = x[1]; th.setAttribute('aria-label', x[1]); head.appendChild(th); });
    var thead = h('thead'); thead.appendChild(head); table.appendChild(thead);
    var body = h('tbody');
    rows.forEach(function (r) {
      var tr = h('tr', r.date === today ? 'today' : '');
      tr.appendChild(h('td', '', r.date === today ? 'Today' : dayLabel(r.date)));
      r.cells.forEach(function (c, i) {
        var td = h('td', 'f'), dot = h('span', 'dot ' + c.cls + (c.late ? ' late' : ''));
        dot.setAttribute('role', 'img'); dot.setAttribute('aria-label', FARD_NAMES[FARD[i]] + ': ' + c.label);
        td.appendChild(dot); tr.appendChild(td);
      });
      tr.appendChild(h('td', 'n', String(r.sunnah))); tr.appendChild(h('td', 'n', String(r.nafl))); tr.appendChild(h('td', 'n', String(r.stars)));
      body.appendChild(tr);
    });
    table.appendChild(body);
    card.appendChild(table);
    host.appendChild(card);
  }

  /* ---------- My profile ---------- */
  function renderProfile() {
    var host = clear($('profile')), card = h('section', 'card');
    card.appendChild(h('h1', '', 'My profile'));
    var pic = h('div', 'profile-pic');
    pic.appendChild(avatarNode(true));
    var actions = h('div', 'actions');
    var chooser = h('label', 'file-btn', child.avatar ? 'Change picture' : 'Add a picture');
    var file = document.createElement('input'); file.type = 'file'; file.accept = 'image/png,image/jpeg,image/webp';
    chooser.appendChild(file); actions.appendChild(chooser);
    if (child.avatar) {
      var remove = h('button', 'ghost', 'Remove picture'); remove.type = 'button';
      remove.onclick = function () {
        api('DELETE', 'track/avatar').then(function (j) { child.avatar = j.avatar || ''; saveChild(); profileMessage = { text: 'Picture removed.', ok: true }; render(); }).catch(profileFail);
      };
      actions.appendChild(remove);
    }
    pic.appendChild(actions); card.appendChild(pic);
    var status = h('p', 'status' + (profileMessage.ok ? ' ok' : ''), profileMessage.text);
    status.setAttribute('role', 'status');
    file.onchange = function () {
      var chosen = file.files && file.files[0];
      if (!chosen) return;
      status.textContent = 'Uploading\u2026';
      M.scalePicture(chosen, 512).then(function (blob) {
        var data = new FormData(); data.append('file', blob, 'picture.jpg');
        return fetch('/api/track/avatar', { method: 'POST', credentials: 'same-origin', headers: { 'X-Salah-Screen': '1' }, body: data });
      }).then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (j) { if (!r.ok) throw new Error(j.error || 'Could not save that picture'); return j; });
      }).then(function (j) { child.avatar = j.avatar || ''; saveChild(); profileMessage = { text: 'Picture saved.', ok: true }; render(); }).catch(profileFail);
    };

    var name = document.createElement('input'); name.maxLength = 40; name.value = child.displayName || ''; name.placeholder = child.name;
    var age = document.createElement('input'); age.type = 'number'; age.min = '0'; age.max = '120'; age.inputMode = 'numeric'; age.value = child.age ? String(child.age) : '';
    var dob = document.createElement('input'); dob.type = 'date'; dob.value = child.birthdate || '';
    [['Display name', name], ['Age (optional)', age], ['Date of birth (optional)', dob]].forEach(function (x) {
      var label = h('label', '', x[0]); label.appendChild(x[1]); card.appendChild(label);
    });
    card.appendChild(h('p', 'note', 'Only your family can see your age and date of birth.'));
    var save = h('button', '', 'Save profile'); save.type = 'button';
    save.onclick = function () {
      api('PUT', 'track/profile', { displayName: name.value, age: Number(age.value) || 0, birthdate: dob.value }).then(function (j) {
        child.displayName = j.displayName || ''; child.age = j.age || 0; child.birthdate = j.birthdate || '';
        saveChild(); profileMessage = { text: 'Profile saved.', ok: true }; render();
      }).catch(profileFail);
    };
    card.appendChild(save); card.appendChild(status);
    host.appendChild(card);
  }
  function profileFail(err) {
    if (err.status === 401) { showLogin(); return; }
    profileMessage = { text: err.message, ok: false };
    render();
  }
  function saveChild() { try { localStorage.setItem(childKey, JSON.stringify(child)); } catch (e) { } }

  /* ---------- menu and routes ---------- */
  function closeMenu() { $('menu').hidden = true; $('menuBtn').setAttribute('aria-expanded', 'false'); }
  $('menuBtn').onclick = function (e) {
    e.stopPropagation();
    var open = $('menu').hidden;
    $('menu').hidden = !open; $('menuBtn').setAttribute('aria-expanded', String(open));
  };
  document.addEventListener('click', function (e) { if (!$('menu').hidden && !$('menu').contains(e.target)) closeMenu(); });
  document.addEventListener('keydown', function (e) { if (e.key === 'Escape' && !$('menu').hidden) { closeMenu(); $('menuBtn').focus(); } });
  document.querySelectorAll('#menu [data-route]').forEach(function (b) {
    b.onclick = function () {
      closeMenu();
      var target = '#' + b.dataset.route;
      if (location.hash !== target) location.hash = target; else render();
    };
  });
  window.addEventListener('hashchange', function () { closeMenu(); profileMessage = { text: '', ok: true }; window.scrollTo(0, 0); render(); });

  /* ---------- sign in and out ---------- */
  function showLogin() {
    child = null; closeMenu();
    $('menuBtn').hidden = true; $('loginCard').hidden = false;
    ROUTES.forEach(function (r) { $(r).hidden = true; });
  }
  function start(me) {
    child = me; saveChild();
    helpPending = !localStorage.getItem(helpKey);
    return M.loadConfig(site).then(function (x) {
      cfg = x.cfg;
      if (!location.hash) history.replaceState(null, '', location.pathname + location.search + '#today');
      render();
      return sync();
    });
  }
  $('login').onsubmit = function (e) {
    e.preventDefault();
    $('error').textContent = '';
    api('POST', 'track/login?site=' + encodeURIComponent(site), { code: $('code').value.toLowerCase(), name: $('name').value, pin: $('pin').value, site: site })
      .then(function () { return api('GET', 'track/me'); })
      .then(start)
      .catch(function (err) { $('error').textContent = err.message; });
  };
  $('logout').onclick = function () {
    api('POST', 'track/logout', {}).finally(function () {
      try { localStorage.removeItem(childKey); if (child) { localStorage.removeItem(cacheKey()); localStorage.removeItem(queueKey); } } catch (e) { }
      history.replaceState(null, '', location.pathname + location.search);
      location.reload();
    });
  };
  window.addEventListener('online', sync);
  // Refresh Today every minute so a prayer unlocks as soon as its time starts.
  setInterval(function () { if (child && currentRoute() === 'today') renderToday(); }, 60000);

  // Open the app: the signed in cookie lasts a year, so a returning child goes straight to Today.
  api('GET', 'track/me').then(start).catch(function (err) {
    if (err.status === 401) return;
    // Offline: use the copy kept on this device.
    try {
      child = JSON.parse(localStorage.getItem(childKey) || 'null');
      if (child) logs = JSON.parse(localStorage.getItem(cacheKey()) || '{}');
    } catch (e) { child = null; }
    if (child) M.loadConfig(site).then(function (x) { cfg = x.cfg; render(); });
  });
  if ('serviceWorker' in navigator) navigator.serviceWorker.register('sw.js').catch(function () { });
})();
