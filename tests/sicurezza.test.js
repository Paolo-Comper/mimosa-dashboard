/* Regressione sicurezza lato browser (Node, senza dipendenze).
 *
 * Carica src/sensore.js in un contesto vm con un DOM minimo e verifica che la
 * voce "Aggiungi «...»" non interpreti HTML introdotto dall'utente.
 *
 * Uso: node tests/sicurezza.test.js
 */
'use strict';

const fs = require('fs');
const path = require('path');
const vm = require('vm');
const assert = require('assert');

const sorgente = fs.readFileSync(path.join(__dirname, '..', 'src', 'sensore.js'), 'utf8');

const sandbox = {
  console,
  sensoreInput: { value: 'zzz<img src=x onerror="window.__selfXss=1">' },
  sensoreList: { innerHTML: '', querySelector: () => null },
  osservatorioSelect: { value: 'mimosa' },
  sensoriSuggeriti: () => [],
  sensoreScelto: () => '',
  sensoreCombo: null,
  sensoreAperto: false,
  sensoreIndiceAttivo: -1
};

vm.runInNewContext(sorgente + `
renderSensoreMenu();
if (sensoreList.innerHTML.indexOf('&lt;img') === -1) {
  throw new Error('la voce nuovo sensore non è stata escapata: ' + sensoreList.innerHTML);
}
if (sensoreList.innerHTML.indexOf('<img') !== -1) {
  throw new Error('HTML non escapato nella voce nuovo sensore: ' + sensoreList.innerHTML);
}
`, sandbox, { filename: 'sensore.js' });

// Verifica diretta anche dell'helper usato dal ramo "esistente".
assert.strictEqual(sandbox.sfuggiSensore('<img src=x onerror=1>'), '&lt;img src=x onerror=1&gt;');

// L'export non deve più marcare i record con una GET: dopo i download il
// frontend chiama la POST /api/export/mark.
const exportSrc = fs.readFileSync(path.join(__dirname, '..', 'src', 'export.js'), 'utf8');
const chiamate = [];
const sandboxExport = {
  currentOsservatorio: 'mimosa',
  currentSensore: 's1',
  $: id => ({ checked: id === 'fmtCSV' }),
  document: {
    createElement: () => ({
      style: {},
      click() { chiamate.push(['download', this.href]); },
      remove() {}
    }),
    body: { appendChild() {} }
  },
  apiRichiesta: (percorso, metodo, body) => {
    chiamate.push([percorso, metodo, body]);
    return Promise.resolve({ ok: true });
  },
  aggiornaStatistiche: () => Promise.resolve(),
  updateDashboard: () => {},
  setTimeout: fn => fn(),
  alert: () => {},
  confirm: () => true
};

(async () => {
  vm.runInNewContext(exportSrc + '\nesportaSelezionati();', sandboxExport, { filename: 'export.js' });
  await Promise.resolve();
  await Promise.resolve();
  const mark = chiamate.find(c => c[0] === '/api/export/mark');
  assert.ok(mark, 'la POST /api/export/mark deve essere chiamata');
  assert.strictEqual(mark[1], 'POST');
  assert.strictEqual(mark[2].osservatorio, 'mimosa');
  assert.strictEqual(mark[2].sensore, 's1');
  assert.ok(chiamate.some(c => c[0] === 'download' && String(c[1]).indexOf('format=csv') !== -1));
  console.log('OK: verifiche di sicurezza frontend superate');
})().catch(err => {
  console.error(err);
  process.exit(1);
});
