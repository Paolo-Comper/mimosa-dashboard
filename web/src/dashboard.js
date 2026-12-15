/* ===== MIMOSA - Dashboard Render ===== */

function updateDashboard() {
  var filtered = selezione.filtra(allData);

  dataCount.textContent = (totaleCampioni || 0).toLocaleString('it-IT');
  $('exportedCount').textContent = (esportatiCampioni || 0).toLocaleString('it-IT');

  var info = document.getElementById('archiveInfo');
  if (info) {
    var mb = (dimensioneDB || 0) / (1024 * 1024);
    info.textContent = (totaleCampioni || 0).toLocaleString('it-IT') + ' campioni' +
      (mb >= 0.1 ? ' · ' + mb.toFixed(1) + ' MB' : '');
  }

  // Limit warning
  var warn = document.getElementById('limitWarning');
  var totalEl = document.getElementById('totalSamples');
  if ((totaleCampioni || 0) > 50) {
    warn.style.display = 'flex';
    totalEl.textContent = (totaleCampioni || 0).toLocaleString('it-IT');
  } else {
    warn.style.display = 'none';
  }

  if (filtered.length === 0) {
    ['cv-pm1','cv-pm25','cv-pm10','cv-temp','cv-hum','cv-press','cv-gps'].forEach(function(id) {
      $(id).textContent = '\u2014';
    });
    $('cv-gps-sats').textContent = '';
    tableBody.innerHTML = '<tr><td colspan="14" style="text-align:center;padding:20px;color:#5d6f80;">Nessun dato ricevuto</td></tr>';
    updateCharts([]);
    lastUpdate.textContent = '\u2014';
    return;
  }

  var latest = filtered[filtered.length - 1];
  var pms = latest.pms || {};

  // Current values
  $('cv-pm1').textContent   = pms.pm1 != null ? pms.pm1 : '\u2014';
  $('cv-pm25').textContent  = pms.pm25 != null ? pms.pm25 : '\u2014';
  $('cv-pm10').textContent  = pms.pm10 != null ? pms.pm10 : '\u2014';
  $('cv-temp').textContent  = fmtTemp(valoreConPrecedenza(latest, 'temperature', SORGENTI_TEMP));
  $('cv-hum').textContent   = fmt(valoreConPrecedenza(latest, 'humidity', SORGENTI_HUM), 0);
  $('cv-press').textContent = fmt(pressioneHpa(latest), 1);

  // La posizione viene da virtual_gps (nuovo firmware) o, in fallback, da gps.
  var pos = posizioneGPS(latest);
  if (pos) {
    $('cv-gps').textContent = pos.lat.toFixed(4) + ', ' + pos.lon.toFixed(4);
    var dettaglio;
    if (pos.legacy) {
      dettaglio = pos.sats != null ? 'sats ' + pos.sats : 'GPS a bordo';
    } else {
      dettaglio = etichettaSorgenteGPS(pos.hwPos);
      if (pos.accuracy != null) dettaglio += ' \u00b1 ' + fmtDistanza(pos.accuracy);
    }
    $('cv-gps-sats').textContent = dettaglio;
  } else {
    $('cv-gps').textContent = '\u2014';
    $('cv-gps-sats').textContent = '';
  }

  lastUpdate.textContent = fmtTime(latest.timestamp);

  // Map
  if (window.aggiornaMappa) {
    window.aggiornaMappa(filtered);
  }

  // Table (last 50, reversed)
  var rows = filtered.slice(-50).reverse();
  tableBody.innerHTML = rows.map(function(d) {
    var p = d.pms || {}, dh = d.dht22 || {}, b = d.bme280 || {}, v = d.virtual || {};
    var pos = posizioneGPS(d);
    return '<tr' + (d.exported ? ' class="exported"' : '') + '>'
      + '<td>' + fmtTime(d.timestamp) + '</td>'
      + '<td>' + sfuggiHTML(d.osservatorio || '\u2014') + '</td>'
      + '<td>' + sfuggiHTML(d.sensore || '\u2014') + '</td>'
      + '<td>' + sfuggiHTML(p.pm1 != null ? p.pm1 : '\u2014') + '</td>'
      + '<td>' + sfuggiHTML(p.pm25 != null ? p.pm25 : '\u2014') + '</td>'
      + '<td>' + sfuggiHTML(p.pm10 != null ? p.pm10 : '\u2014') + '</td>'
      + '<td>' + fmtTemp(p.temperature) + '</td>'
      + '<td>' + fmtTemp(dh.temperature) + '</td>'
      + '<td>' + fmtTemp(b.temperature) + '</td>'
      + '<td>' + fmtTemp(v.temperature) + '</td>'
      + '<td>' + fmt(valoreConPrecedenza(d, 'humidity', SORGENTI_HUM), 0) + '</td>'
      + '<td>' + fmt(pressioneHpa(d), 1) + '</td>'
      + '<td>' + (pos ? pos.lat.toFixed(4) : '\u2014') + '</td>'
      + '<td>' + (pos ? pos.lon.toFixed(4) : '\u2014') + '</td>'
      + '</tr>';
  }).join('');

  updateCharts(filtered);
}

function updateCharts(data) {
  if (typeof Chart === 'undefined' || !chartPM || !chartTemp || !chartHum || !chartPress) {
    return; // grafici non disponibili: il resto della dashboard funziona lo stesso
  }
  var last50 = data.slice(-50);
  var labels = last50.map(function(d) { return fmtTimeShort(d.timestamp); });

  chartPM.data.labels = labels;
  chartPM.data.datasets[0].data = last50.map(function(d) { var p = d.pms; return p ? p.pm1 : null; });
  chartPM.data.datasets[1].data = last50.map(function(d) { var p = d.pms; return p ? p.pm25 : null; });
  chartPM.data.datasets[2].data = last50.map(function(d) { var p = d.pms; return p ? p.pm10 : null; });
  chartPM.update('none');

  chartTemp.data.labels = labels;
  chartTemp.data.datasets[0].data = last50.map(function(d) { var p = d.pms; return p ? p.temperature : null; });
  chartTemp.data.datasets[1].data = last50.map(function(d) { var p = d.dht22; return p ? p.temperature : null; });
  chartTemp.data.datasets[2].data = last50.map(function(d) { var p = d.bme280; return p ? p.temperature : null; });
  chartTemp.data.datasets[3].data = last50.map(function(d) { var p = d.virtual; return p ? p.temperature : null; });
  chartTemp.update('none');

  chartHum.data.labels = labels;
  chartHum.data.datasets[0].data = last50.map(function(d) { var p = d.pms; return p ? p.humidity : null; });
  chartHum.data.datasets[1].data = last50.map(function(d) { var p = d.dht22; return p ? p.humidity : null; });
  chartHum.data.datasets[2].data = last50.map(function(d) { var p = d.bme280; return p ? p.humidity : null; });
  chartHum.data.datasets[3].data = last50.map(function(d) { var p = d.virtual; return p ? p.humidity : null; });
  chartHum.update('none');

  chartPress.data.labels = labels;
  chartPress.data.datasets[0].data = last50.map(function(d) {
    var p = d.bme280;
    return p && p.pressure != null ? normalizzaPressione(p.pressure) : null;
  });
  chartPress.data.datasets[1].data = last50.map(function(d) {
    var p = d.virtual;
    return p && p.pressure != null ? normalizzaPressione(p.pressure) : null;
  });
  chartPress.update('none');
}
