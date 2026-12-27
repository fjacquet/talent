// Runs before the first paint: the chosen theme must not wait for the application script.
try {
  var theme = localStorage.getItem('talent.theme')
  if (theme === 'light' || theme === 'dark') document.documentElement.dataset.theme = theme
} catch (e) {
  // Storage blocked: the theme follows the device.
}
