/* ===== MIMOSA - Selettore sensore con autocompletamento ===== */
/* Trasforma il vecchio <select> in una casella di ricerca: propone i sensori
   già presenti nell'archivio (API /api/sensori) e permette di aggiungerne di
   nuovi scrivendone il nome. Il topic resta {osservatorio}/{sensore}/data. */

var sensoreIndiceAttivo = -1;
var sensoreVoci = [];
var sensoreAperto = false;

function normalizzaSensore(s) {
  return String(s || '').toLowerCase().trim();
}

function sfuggiSensore(s) {
  return String(s).replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}

function evidenziaSensore(testo, query) {
  if (!query) return sfuggiSensore(testo);
  var i = normalizzaSensore(testo).indexOf(query);
  if (i === -1) return sfuggiSensore(testo);
  return sfuggiSensore(testo.slice(0, i)) +
    '<mark>' + sfuggiSensore(testo.slice(i, i + query.length)) + '</mark>' +
    sfuggiSensore(testo.slice(i + query.length));
}

// Estrae il nome del sensore se l'utente incolla un topic completo
// (es. "mimosa/esp32-01/data" -> "esp32-01").
function nomeSensoreDaTesto(testo) {
  var parti = String(testo || '').trim().split('/').filter(Boolean);
  if (parti.length && parti[parti.length - 1] === 'data') parti.pop();
  return parti.length ? parti[parti.length - 1] : '';
}

function costruisciVociSensore(query) {
  var q = normalizzaSensore(query);
  var sensori = sensoriSuggeriti();
  var voci = [];

  // Sensori esistenti: filtro semplice sul nome
  sensori.forEach(function (s) {
    if (!q || normalizzaSensore(s).indexOf(q) !== -1) {
      voci.push({ tipo: 'esistente', sensore: s, etichetta: s });
    }
  });

  // Possibilità di aggiungere un nuovo sensore se il testo non esiste
  var esiste = sensori.some(function (s) { return normalizzaSensore(s) === q; });
  if (q && !esiste) {
    var nomeNuovo = nomeSensoreDaTesto(query);
    if (nomeNuovo) {
      voci.push({ tipo: 'nuovo', sensore: nomeNuovo, etichetta: nomeNuovo });
    }
  }

  return voci;
}

function renderSensoreMenu() {
  if (!sensoreList) return;
  var query = sensoreInput ? sensoreInput.value : '';
  sensoreVoci = costruisciVociSensore(query);

  if (!sensoreVoci.length) {
    sensoreList.innerHTML = '<div class="combo-empty">Nessun sensore trovato. Digita un nome per aggiungerlo.</div>';
    return;
  }

  var html = '<div class="combo-group-title">Sensori disponibili · ' +
    sfuggiSensore(selezione.osservatorio()) + '</div>';

  var scelto = selezione.sensoreScelto();
  sensoreVoci.forEach(function (v, i) {
    var attivo = i === sensoreIndiceAttivo ? ' active' : '';
    var sel = (v.sensore === scelto) ? ' selected' : '';
    var nomeMostrato = v.tipo === 'nuovo'
      ? 'Aggiungi «' + sfuggiSensore(v.etichetta) + '»'
      : evidenziaSensore(v.etichetta, normalizzaSensore(query));

    html += '<div class="combo-item ' + v.tipo + attivo + sel + '"' +
      ' role="option" aria-selected="' + (v.sensore === scelto) + '"' +
      ' data-index="' + i + '">' +
      '<span class="labels">' +
        '<span class="sensor-name">' + nomeMostrato + '</span>' +
      '</span>' +
      '<span class="check">' +
        '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" ' +
        'stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
        '<path d="m5 12 5 5L20 7"/></svg>' +
      '</span>' +
    '</div>';
  });

  sensoreList.innerHTML = html;

  if (sensoreIndiceAttivo >= 0) {
    var el = sensoreList.querySelector('.combo-item.active');
    if (el && el.scrollIntoView) el.scrollIntoView({ block: 'nearest' });
  }
}

function apriSensoreMenu() {
  if (sensoreAperto || !sensoreCombo) return;
  sensoreAperto = true;
  sensoreCombo.classList.add('open');
  if (sensoreInput) sensoreInput.setAttribute('aria-expanded', 'true');
  sensoreIndiceAttivo = -1;
  renderSensoreMenu();
}

function chiudiSensoreMenu() {
  if (!sensoreAperto || !sensoreCombo) return;
  sensoreAperto = false;
  sensoreCombo.classList.remove('open');
  if (sensoreInput) sensoreInput.setAttribute('aria-expanded', 'false');
  sensoreIndiceAttivo = -1;
}

// Mostra un sensore nella casella senza notificare la selezione.
function impostaSensoreUI(nome) {
  if (!sensoreInput) return;
  sensoreInput.value = nome || '';
  sensoreInput.removeAttribute('aria-invalid');
  if (sensoreCombo) {
    sensoreCombo.classList.toggle('has-value', !!sensoreInput.value);
    sensoreCombo.classList.remove('errore');
  }
}

// Imposta la selezione letta dal server (es. riconnessione automatica).
function impostaSensoreDaServer(nome) {
  if (nome && nome !== ALL) {
    addSensore(nome);
    impostaSensoreUI(nome);
    selezione.impostaSensore(nome);
  } else {
    impostaSensoreUI('');
    selezione.impostaSensore(ALL);
  }
}

function selezionaSensoreVoce(voce) {
  if (!voce) return;
  addSensore(voce.sensore);
  impostaSensoreUI(voce.sensore);
  selezione.impostaSensore(voce.sensore);
  chiudiSensoreMenu();
  if (sensoreInput) sensoreInput.focus();
  onSelectionChange();
}

function ripristinaSensoreUI() {
  var sensore = selezione.sensore();
  impostaSensoreUI(sensore && sensore !== ALL ? sensore : '');
}

// Ricarica l'elenco dall'archivio e ridisegna il menu.
function aggiornaSensoriElenco() {
  return caricaSensoriArchivio().then(function () {
    var scelto = selezione.sensoreScelto();
    if (scelto && sensoriSuggeriti().indexOf(scelto) === -1) {
      impostaSensoreUI('');
      selezione.impostaSensore(ALL);
    }
    renderSensoreMenu();
  });
}

function inizializzaSensoreCombobox() {
  if (!sensoreInput) return;
  var sensore = selezione.sensore();
  impostaSensoreUI(sensore && sensore !== ALL ? sensore : '');

  sensoreInput.addEventListener('focus', function () {
    apriSensoreMenu();
    aggiornaSensoriElenco();
  });

  sensoreInput.addEventListener('input', function () {
    sensoreCombo.classList.remove('errore');
    sensoreInput.removeAttribute('aria-invalid');
    sensoreAperto = true;
    if (sensoreCombo) sensoreCombo.classList.add('open');
    sensoreInput.setAttribute('aria-expanded', 'true');
    sensoreIndiceAttivo = -1;
    if (sensoreCombo) sensoreCombo.classList.toggle('has-value', !!sensoreInput.value);
    renderSensoreMenu();
  });

  sensoreInput.addEventListener('keydown', function (e) {
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (!sensoreAperto) apriSensoreMenu();
      if (sensoreVoci.length) {
        sensoreIndiceAttivo = (sensoreIndiceAttivo + 1) % sensoreVoci.length;
        renderSensoreMenu();
      }
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (!sensoreAperto) apriSensoreMenu();
      if (sensoreVoci.length) {
        sensoreIndiceAttivo = sensoreIndiceAttivo <= 0 ? sensoreVoci.length - 1 : sensoreIndiceAttivo - 1;
        renderSensoreMenu();
      }
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (sensoreAperto && sensoreIndiceAttivo >= 0 && sensoreVoci[sensoreIndiceAttivo]) {
        selezionaSensoreVoce(sensoreVoci[sensoreIndiceAttivo]);
      } else if (sensoreAperto && sensoreVoci.length === 1) {
        selezionaSensoreVoce(sensoreVoci[0]);
      } else {
        var q = normalizzaSensore(sensoreInput.value);
        if (q) {
          var esiste = sensoriSuggeriti().some(function (s) { return normalizzaSensore(s) === q; });
          if (!esiste) {
            selezionaSensoreVoce({ tipo: 'nuovo', sensore: nomeSensoreDaTesto(sensoreInput.value) });
          } else {
            selezionaSensoreVoce({ tipo: 'esistente', sensore: sensoreInput.value.trim() });
          }
        } else {
          chiudiSensoreMenu();
        }
      }
    } else if (e.key === 'Escape') {
      e.preventDefault();
      chiudiSensoreMenu();
      ripristinaSensoreUI();
    } else if (e.key === 'Tab') {
      chiudiSensoreMenu();
      ripristinaSensoreUI();
    }
  });

  sensoreList.addEventListener('mousedown', function (e) {
    var item = e.target.closest('.combo-item');
    if (!item) return;
    e.preventDefault();
    var i = parseInt(item.getAttribute('data-index'), 10);
    if (sensoreVoci[i]) selezionaSensoreVoce(sensoreVoci[i]);
  });

  document.addEventListener('mousedown', function (e) {
    if (sensoreCombo && !sensoreCombo.contains(e.target)) {
      chiudiSensoreMenu();
      ripristinaSensoreUI();
    }
  });

  var arrow = document.getElementById('sensoreArrow');
  if (arrow) {
    arrow.addEventListener('click', function () {
      if (sensoreAperto) {
        chiudiSensoreMenu();
      } else {
        sensoreInput.focus();
        apriSensoreMenu();
      }
    });
  }

  var clear = document.getElementById('sensoreClear');
  if (clear) {
    clear.addEventListener('click', function () {
      impostaSensoreUI('');
      selezione.impostaSensore(ALL);
      onSelectionChange();
      sensoreInput.focus();
      sensoreAperto = true;
      if (sensoreCombo) sensoreCombo.classList.add('open');
      sensoreInput.setAttribute('aria-expanded', 'true');
      renderSensoreMenu();
    });
  }
}
