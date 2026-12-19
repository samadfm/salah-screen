(function (M) {
  'use strict';
  function parse(version) {
    var match = /^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$/.exec(version || '');
    return match ? match.slice(1).map(Number) : null;
  }
  M.isNewerRelease = function (runningVersion, latestVersion) {
    var running = parse(runningVersion), latest = parse(latestVersion);
    if (!running || !latest) return false;
    for (var i = 0; i < 3; i++) {
      if (latest[i] !== running[i]) return latest[i] > running[i];
    }
    return false;
  };
})(window.SalahScreen);
