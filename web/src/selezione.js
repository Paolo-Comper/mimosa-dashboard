/* ===== MIMOSA - Modulo selezione ===== */
/* Unico proprietario di osservatorio, sensore, topic derivato, filtro dei
   campioni e parametri di query. Le viste leggono e aggiornano solo questo
   modulo invece di condividere variabili globali sparse. */

var selezione = (function () {
  var osservatorio = DEFAULT_OSSERVATORIO;
  var sensore = ALL;

  function normalizzaSensore(nome) {
    return (nome && nome !== ALL) ? nome : ALL;
  }

  function sensoreScelto() {
    return sensoreInput && sensoreInput.value ? sensoreInput.value.trim() : '';
  }

  function imposta(nuovoOsservatorio, nuovoSensore) {
    if (nuovoOsservatorio) osservatorio = nuovoOsservatorio;
    sensore = normalizzaSensore(nuovoSensore);
  }

  function impostaOsservatorio(nome) {
    if (nome) osservatorio = nome;
  }

  function impostaSensore(nome) {
    sensore = normalizzaSensore(nome);
  }

  function topic() {
    var s = sensoreScelto();
    if (!s) s = (sensore && sensore !== ALL) ? sensore : ALL;
    return osservatorio + '/' + s + '/data';
  }

  function appartiene(d) {
    return !!d && d.osservatorio === osservatorio &&
      (sensore === ALL || !sensore || d.sensore === sensore);
  }

  function filtra(dati) {
    return (dati || []).filter(appartiene);
  }

  function query(extra) {
    var parti = [];
    if (extra) parti.push(extra);
    parti.push('osservatorio=' + encodeURIComponent(osservatorio || ''));
    parti.push('sensore=' + encodeURIComponent(sensore || ''));
    return '?' + parti.join('&');
  }

  return {
    osservatorio: function () { return osservatorio; },
    sensore: function () { return sensore; },
    sensoreScelto: sensoreScelto,
    imposta: imposta,
    impostaOsservatorio: impostaOsservatorio,
    impostaSensore: impostaSensore,
    topic: topic,
    appartiene: appartiene,
    filtra: filtra,
    query: query
  };
})();
