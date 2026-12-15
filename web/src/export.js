/* ===== MIMOSA - Esportazione e gestione dati (lato server) ===== */
/* CSV/JSON vengono generati in streaming dal server Go: qui si apre solo il
   download. Lo storico completo non passa più dalla memoria del browser. */

function urlExport(formato, token) {
  return '/api/export?format=' + encodeURIComponent(formato) +
    '&token=' + encodeURIComponent(token || '');
}

function scaricaFormato(formato, token) {
  var a = document.createElement('a');
  a.href = urlExport(formato, token);
  a.download = '';
  a.style.display = 'none';
  document.body.appendChild(a);
  a.click();
  setTimeout(function () { a.remove(); }, 1000);
}

// Scarica i formati richiesti e poi aggiorna il contatore "Esportati".
function esportaSelezionati() {
  var formati = [];
  if ($('fmtCSV').checked) formati.push('csv');
  if ($('fmtJSON').checked) formati.push('json');
  if (formati.length === 0) {
    alert('Seleziona almeno un formato (CSV o JSON).');
    return;
  }
  var osservatorio = selezione.osservatorio() || '';
  var sensore = selezione.sensore() || '';
  // La sessione lato server fissa lo snapshot dei record da esportare: i
  // download usano il token e la marcatura è una POST esplicita.
  apiRichiesta('/api/export/session', 'POST', {
    osservatorio: osservatorio,
    sensore: sensore
  })
    .then(function (sessione) {
      formati.forEach(function (f, i) {
        setTimeout(function () { scaricaFormato(f, sessione.token); }, i * 700);
      });
      return apiRichiesta('/api/export/commit', 'POST', { token: sessione.token });
    })
    .then(function () { return aggiornaStatistiche(); })
    .then(updateDashboard)
    .catch(function (err) { alert('Errore: ' + err.message); });
}

function clearExported() {
  if (!confirm('Cancellare dal database tutti i dati già esportati?')) return;
  apiRichiesta('/api/exported', 'DELETE')
    .then(function () { return ricaricaSelezione(); })
    .catch(function (err) { alert('Errore: ' + err.message); });
}

function clearData() {
  if (!confirm('Cancellare TUTTI i dati ricevuti dall\'archivio?')) return;
  apiRichiesta('/api/samples', 'DELETE')
    .then(function () { return ricaricaSelezione(); })
    .catch(function (err) { alert('Errore: ' + err.message); });
}
