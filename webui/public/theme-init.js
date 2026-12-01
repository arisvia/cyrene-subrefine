// 防主题闪烁（Zero-FOUC）首屏引导脚本。
// 必须是外部 classic script（而非 inline）：这样 CSP 可保持 script-src 'self' 严格模式，
// 无需退让到 'unsafe-inline'。外部 classic script 在 head 中同步加载，
// 仍在首屏绘制前执行完毕，闪烁抑制行为与 inline 版本一致。
// 结构对齐 cyrene-ui v0.3.0 的 theme/theme-init.js（本应用无壁纸功能，省略壁纸块），
// 存储前缀为 cyrene-subrefine；升级首载时旧 subrefine-* 键尚未被模块迁移，
// 这里只读回退一次，避免浅色用户闪一次暗色。
(function () {
  try {
    var mode = localStorage.getItem('cyrene-subrefine-theme');
    if (mode === null) mode = localStorage.getItem('subrefine-theme');
    if (mode === 'light') document.documentElement.classList.add('light');
    if (mode === 'dark') document.documentElement.classList.remove('light');
    var tc = localStorage.getItem('cyrene-subrefine-theme-color');
    if (tc === null) tc = localStorage.getItem('subrefine-theme-color');
    if (tc) document.documentElement.dataset.themeColor = tc;
  } catch (e) {}
})();
