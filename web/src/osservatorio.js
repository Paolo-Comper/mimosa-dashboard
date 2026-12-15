/* ===== MIMOSA - Selettore osservatorio ===== */
/* Il <select> nativo viene tenuto nascosto come sorgente di stato (così il
   resto del codice continua a usare observatorioSelect.value/options), mentre
   la lista visibile è personalizzata: stesso aspetto blu del campo Sensore. */

var osservatorioAperto = false;
var osservatorioIndiceAttivo = -1;

function sincronizzaOsservatorioUI() {
  var label = document.getElementById('osservatorioLabel');
  if (!label || !osservatorioSelect) return;
  var i = osservatorioSelect.selectedIndex;
  var nome = i >= 0 ? osservatorioSelect.options[i].textContent : '';
  label.textContent = nome || '\u2014';
}

function renderOsservatorioMenu() {
  var menu = document.getElementById('osservatorioMenu');
  if (!menu) return;
  menu.innerHTML = '';
  var scelto = osservatorioSelect.value;

  for (var i = 0; i < osservatorioSelect.options.length; i++) {
    var opt = osservatorioSelect.options[i];
    var li = document.createElement('li');
    li.className = 'select-option' + (i === osservatorioIndiceAttivo ? ' active' : '');
    li.setAttribute('role', 'option');
    li.setAttribute('data-value', opt.value);
    li.setAttribute('data-index', String(i));
    li.setAttribute('aria-selected', String(opt.value === scelto));
    li.tabIndex = -1;

    var testo = document.createElement('span');
    testo.textContent = opt.textContent;
    li.appendChild(testo);

    var check = document.createElement('span');
    check.className = 'check';
    check.innerHTML = '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" ' +
      'stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
      '<path d="m5 12 5 5L20 7"/></svg>';
    li.appendChild(check);

    menu.appendChild(li);
  }
}

function apriOsservatorioMenu() {
  var menu = document.getElementById('osservatorioMenu');
  var wrap = document.getElementById('osservatorioWrap');
  var btn = document.getElementById('osservatorioButton');
  if (!menu || !wrap || !btn || osservatorioAperto) return;

  osservatorioAperto = true;
  osservatorioIndiceAttivo = osservatorioSelect.selectedIndex;
  renderOsservatorioMenu();
  menu.hidden = false;
  wrap.classList.add('open');
  btn.setAttribute('aria-expanded', 'true');

  var attivo = menu.querySelector('.select-option.active');
  if (attivo) attivo.focus();
}

function chiudiOsservatorioMenu() {
  var menu = document.getElementById('osservatorioMenu');
  var wrap = document.getElementById('osservatorioWrap');
  var btn = document.getElementById('osservatorioButton');
  if (!osservatorioAperto) return;

  osservatorioAperto = false;
  osservatorioIndiceAttivo = -1;
  if (menu) menu.hidden = true;
  if (wrap) wrap.classList.remove('open');
  if (btn) btn.setAttribute('aria-expanded', 'false');
}

function selezionaOsservatorio(valore) {
  if (valore == null) return;
  osservatorioSelect.value = valore;
  sincronizzaOsservatorioUI();
  chiudiOsservatorioMenu();
  osservatorioSelect.dispatchEvent(new Event('change', { bubbles: true }));
}

function inizializzaOsservatorioSelect() {
  var btn = document.getElementById('osservatorioButton');
  var menu = document.getElementById('osservatorioMenu');
  if (!btn || !menu || !osservatorioSelect) return;

  btn.addEventListener('click', function (e) {
    e.stopPropagation();
    if (osservatorioAperto) chiudiOsservatorioMenu();
    else apriOsservatorioMenu();
  });

  btn.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowDown' || e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      apriOsservatorioMenu();
    } else if (e.key === 'Escape') {
      e.preventDefault();
      chiudiOsservatorioMenu();
    }
  });

  menu.addEventListener('mousedown', function (e) {
    var item = e.target.closest('.select-option');
    if (!item) return;
    e.preventDefault();
    selezionaOsservatorio(item.getAttribute('data-value'));
  });

  menu.addEventListener('keydown', function (e) {
    var items = Array.prototype.slice.call(menu.querySelectorAll('.select-option'));
    if (!items.length) return;

    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      var delta = e.key === 'ArrowDown' ? 1 : -1;
      osservatorioIndiceAttivo = (osservatorioIndiceAttivo + delta + items.length) % items.length;
      renderOsservatorioMenu();
      var attivo = menu.querySelector('.select-option.active');
      if (attivo) attivo.focus();
    } else if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      var item = items[osservatorioIndiceAttivo] || items[0];
      if (item) selezionaOsservatorio(item.getAttribute('data-value'));
    } else if (e.key === 'Escape') {
      e.preventDefault();
      chiudiOsservatorioMenu();
      btn.focus();
    }
  });

  document.addEventListener('mousedown', function (e) {
    var wrap = document.getElementById('osservatorioWrap');
    if (osservatorioAperto && wrap && !wrap.contains(e.target)) {
      chiudiOsservatorioMenu();
    }
  });

  osservatorioSelect.addEventListener('change', function () {
    sincronizzaOsservatorioUI();
    chiudiOsservatorioMenu();
  });

  sincronizzaOsservatorioUI();
}
