// Runs before the first paint: the chosen theme, font, menus and hidden amounts must not wait for the application script.
try {
  var choices = { theme: ['light', 'dark'], font: ['legible', 'dyslexic', 'serif'], menu: ['top'], mode: ['advanced'], amounts: ['hidden'], color: ['blue', 'plum', 'terracotta', 'slate'] }
  for (var name in choices) {
    var chosen = localStorage.getItem('talent.' + name)
    if (choices[name].indexOf(chosen) >= 0) document.documentElement.dataset[name] = chosen
  }
} catch (e) {
  // Storage blocked: the theme follows the device, the rest is as usual.
}
