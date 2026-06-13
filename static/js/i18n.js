// i18n client-side translation helper
// Requires window.I18N to be set by the server (injected via seo_head.html)

function t(category, key, fallback) {
  try {
    if (window.I18N && window.I18N[category] && window.I18N[category][key] !== undefined) {
      return window.I18N[category][key];
    }
  } catch(e) {}
  return fallback || (category + '.' + key);
}

function applyTranslations(root) {
  root = root || document;
  root.querySelectorAll('[data-i18n]').forEach(function(el) {
    var parts = el.getAttribute('data-i18n').split('.');
    var text = t(parts[0], parts[1], el.textContent);
    if (el.textContent !== text) el.textContent = text;
  });
  root.querySelectorAll('[data-i18n-placeholder]').forEach(function(el) {
    var parts = el.getAttribute('data-i18n-placeholder').split('.');
    var text = t(parts[0], parts[1], el.placeholder);
    if (el.placeholder !== text) el.placeholder = text;
  });
  root.querySelectorAll('[data-i18n-title]').forEach(function(el) {
    var parts = el.getAttribute('data-i18n-title').split('.');
    var text = t(parts[0], parts[1], el.title);
    if (el.title !== text) el.title = text;
  });
  root.querySelectorAll('[data-i18n-alt]').forEach(function(el) {
    var parts = el.getAttribute('data-i18n-alt').split('.');
    var text = t(parts[0], parts[1], el.alt);
    if (el.alt !== text) el.alt = text;
  });
  root.querySelectorAll('[data-i18n-aria-label]').forEach(function(el) {
    var parts = el.getAttribute('data-i18n-aria-label').split('.');
    var text = t(parts[0], parts[1], el.getAttribute('aria-label'));
    if (el.getAttribute('aria-label') !== text) el.setAttribute('aria-label', text);
  });
}

// Run on page load
document.addEventListener('DOMContentLoaded', function() {
  applyTranslations();
});
