// accord: the interface. One file, no dependencies, no build step.
//
// The page draws what data.js holds and decides nothing about the project
// itself. Positions, staleness, what is planned and what a change means all come
// from `accord build` or `accord serve`, which run the same code as `accord check`.
(() => {
  'use strict';

  let D = window.ACCORD_DATA;
  const app = document.getElementById('app');

  const state = {
    layers: { planned: true, drafted: true },
    selected: null, // the reference of the element in the title block
    preview: null,  // { decision, option }: draw this option instead of the recommended one
    filter: 'all',  // the decision log
    views: {},      // pan and zoom per drawing
    deciding: {},   // the decide form, per decision
  };

  // ---------- small helpers ----------

  const esc = (s) => String(s ?? '').replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  const enc = encodeURIComponent;
  const cap = (s) => (s ? s[0].toUpperCase() + s.slice(1) : s);
  const plural = (n, one, many) => (n === 1 ? `1 ${one}` : `${n} ${many}`);
  const fmtDate = (iso) => {
    const d = new Date(iso + 'T00:00:00');
    return isNaN(d) ? iso : d.toLocaleDateString('en-GB', { day: 'numeric', month: 'short', year: 'numeric' });
  };
  const decision = (id) => D.decisions.find((d) => d.id === id);
  const adr = (id) => (D.adrs || []).find((a) => a.id === id);
  const refLink = (ref, label) => `<a class="ref" href="#/ref/${enc(ref)}">${esc(label ?? ref)}</a>`;
  const elementLabel = (ref) => (D.elements[ref] ? D.elements[ref].label : ref.slice(ref.indexOf(':') + 1));
  const kindWord = { entity: 'Table', field: 'Field', chart: 'Process', state: 'State', transition: 'Move', endpoint: 'Endpoint', doc: 'Page', decision: 'Decision', adr: 'Technical decision' };

  // Which pending changes are drawn right now.
  function visible(p) {
    if (p.phase === 'planned') return state.layers.planned;
    if (!state.layers.drafted) return false;
    const pv = state.preview;
    if (pv && pv.decision === p.decision) return pv.option === p.option;
    return !!p.recommended;
  }

  // How an element is drawn: null when it is not in this view at all (a
  // proposed addition whose layer is off), otherwise its classes and changes.
  function overlay(item) {
    const pend = (item.pending || []).filter(visible);
    if (item.ghost && !pend.length) return null;
    const top = pend.find((p) => p.phase === 'planned') || pend[0];
    const cls = top ? ` is-${top.phase} op-${top.op}` : '';
    return { pend, cls: cls + (item.ghost ? ' ghost' : '') };
  }

  function statusText(d) {
    switch (d.effective) {
      case 'open': return `Open, waiting for ${d.decider}`;
      case 'decided': return 'Decided';
      case 'superseded': return `Superseded by ${d.supersededBy}`;
      case 'withdrawn': return 'Withdrawn';
      case 'noted': return 'Notice';
    }
    return d.effective;
  }

  function phaseTag(d) {
    const total = (d.changes || []).length;
    switch (d.phase) {
      case 'drafted': return '<span class="tag drafted">Drafted</span>';
      case 'planned': return `<span class="tag planned">Planned, ${d.landed} of ${total} built</span>`;
      case 'landed': return '<span class="tag built">Built</span>';
      case 'void': return '<span class="tag quiet">Not built</span>';
    }
    return '';
  }

  function progress(d) {
    const total = (d.changes || []).length;
    let out = '<span class="progress" aria-hidden="true">';
    for (let i = 0; i < total; i++) out += `<i class="${i < d.landed ? 'on' : ''}"></i>`;
    return out + '</span>';
  }

  // ---------- routing ----------

  function route() {
    const parts = location.hash.replace(/^#\/?/, '').split('/').filter(Boolean).map(decodeURIComponent);
    return { name: parts[0] || 'overview', arg: parts.slice(1).join('/') };
  }

  function go(path) {
    if (location.hash === '#' + path) render();
    else location.hash = path;
  }

  // "#/ref/<reference>" is how everything links to a part of the system: it
  // opens the page that shows it, with the thing selected.
  function followRef(ref) {
    const el = D.elements[ref];
    if (!el) { go('/'); return; }
    if (el.kind === 'decision' || el.kind === 'doc' || el.kind === 'adr') { state.selected = null; go(el.where); return; }
    state.selected = ref;
    go(el.where);
  }

  // ---------- the frame ----------

  function shell(r, body) {
    const open = D.decisions.filter((d) => d.status === 'open').length;
    const proposed = (D.adrs || []).filter((a) => a.status === 'proposed').length;
    const nav = [
      ['overview', '/', 'Overview'],
      ['model', '/model', 'Data model'],
      ['processes', '/processes', 'Processes'],
      ['api', '/api', 'API'],
      ['decisions', '/decisions', 'Decisions' + (open ? `<span class="count" title="${open} waiting for a decision">${open}</span>` : '')],
      ['adrs', '/adrs', 'Technical' + (proposed ? `<span class="count" title="${proposed} waiting for a decision">${proposed}</span>` : '')],
      ['work', '/work', 'Work'],
      ['guide', '/guide', 'Guide'],
    ].filter(([name]) => (name !== 'model' || D.model.entities.length) && (name !== 'processes' || D.charts.length) && (name !== 'api' || D.api.endpoints.length) && (name !== 'adrs' || (D.adrs || []).length) && (name !== 'guide' || D.docs.length) && (name !== 'work' || (D.work || []).length));
    const themeNow = document.documentElement.dataset.theme || (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
    return `
      <header class="top">
        <a class="project" href="#/">${esc(D.project.name)}</a>
        <nav aria-label="Sections">
          ${nav.map(([name, path, label]) => `<a href="#${path}"${r.name === name ? ' aria-current="page"' : ''}>${label}</a>`).join('')}
        </nav>
        <div class="right">
          ${D.problems ? `<a class="problems" href="#/problems">${plural(D.problems, 'problem', 'problems')}</a>` : ''}
          <button class="theme" data-act="theme" title="Switch between the paper and the blueprint">${themeNow === 'dark' ? 'Paper' : 'Blueprint'}</button>
        </div>
      </header>
      <main id="main">${body}</main>`;
  }

  // ---------- overview ----------

  function viewOverview() {
    const open = D.decisions.filter((d) => d.status === 'open');
    const planned = D.decisions.filter((d) => d.phase === 'planned');
    const recent = D.decisions.filter((d) => d.status === 'decided' || d.status === 'noted')
      .sort((a, b) => (b.decidedOn || b.raised).localeCompare(a.decidedOn || a.raised)).slice(0, 4);
    const stalePages = D.docs.filter((d) => (d.stale || []).length);
    const techWaiting = (D.adrs || []).filter((a) => a.status === 'proposed');

    const waiting = open.length ? `<ul class="waiting">${open.map((d) => `
        <li>
          <span class="no">${d.id}</span>
          <div>
            <a class="title" href="#/decisions/${d.id}">${esc(d.title)}</a>
            <p class="q">${esc(d.summary)}</p>
            <div class="who">Waiting for <b>${esc(d.decider)}</b> since ${fmtDate(d.raised)}. ${plural(d.options.length, 'option', 'options')}.
              ${(d.stale || []).length ? '<span class="tag look">Being revised</span>' : ''}</div>
          </div>
        </li>`).join('')}</ul>`
      : '<p class="empty">Nothing is waiting for a decision.</p>';

    const building = planned.length ? `
      <h2>Decided and being built</h2>
      <ul class="plain">${planned.map((d) => `
        <li><a href="#/decisions/${d.id}">${esc(d.title)}</a>
          <span class="sub">${progress(d)}${d.landed} of ${plural(d.changes.length, 'change', 'changes')} built. Decided by ${esc(d.decidedBy)} on ${fmtDate(d.decidedOn)}.</span></li>`).join('')}
      </ul>` : '';

    const look = stalePages.length ? `
      <h2>Pages being brought up to date</h2>
      <ul class="plain">${stalePages.map((p) => `<li><a href="#/guide/${enc(p.slug)}">${esc(p.title)}</a><span class="sub">${esc(p.stale.join(' '))}</span></li>`).join('')}</ul>` : '';

    const system = [];
    if (D.model.entities.length) {
      const tables = D.model.entities.filter((e) => !e.ghost);
      system.push(`<li><a href="#/model">Data model</a><span class="sub">${plural(tables.length, 'table or view', 'tables and views')}: what the system keeps track of.</span></li>`);
    }
    for (const c of D.charts) {
      system.push(`<li><a href="#/processes/${enc(c.name)}">${esc(cap(c.title))} process</a><span class="sub">${plural(c.states.filter((s) => !s.ghost).length, 'state', 'states')}: the steps it goes through.</span></li>`);
    }
    if (D.api.endpoints.length) {
      system.push(`<li><a href="#/api">API</a><span class="sub">${plural(D.api.endpoints.filter((e) => !e.ghost).length, 'endpoint', 'endpoints')}: what other software can ask it to do.</span></li>`);
    }
    for (const p of D.docs) {
      system.push(`<li><a href="#/guide/${enc(p.slug)}">${esc(p.title)}</a><span class="sub">${esc(p.summary || 'Guide')}</span></li>`);
    }

    return `<div class="page">
      <h1>${esc(D.project.name)}</h1>
      ${D.project.description ? `<p class="lede">${esc(D.project.description)}</p>` : ''}
      <div class="cover">
        <section>
          <h2>Waiting for a decision</h2>
          ${waiting}
          ${building}
          ${look}
        </section>
        <aside>
          <h2>The system today</h2>
          <ul class="plain">${system.join('')}</ul>
          ${recent.length ? `<h2>Recently settled</h2>
          <ul class="plain">${recent.map((d) => `<li><a href="#/decisions/${d.id}">${esc(d.title)}</a><span class="sub">${d.status === 'noted' ? `Noted ${fmtDate(d.raised)} by ${esc(d.raisedBy)}` : `${esc(optionTitle(d, d.decided))}. ${esc(d.decidedBy)}, ${fmtDate(d.decidedOn)}`}</span></li>`).join('')}</ul>
          <p class="small"><a href="#/decisions">The whole log</a></p>` : ''}
          ${techWaiting.length ? `<h2>Technical decisions waiting</h2>
          <ul class="plain">${techWaiting.map((a) => `<li><a href="#/adrs/${a.id}">${esc(a.title)}</a><span class="sub">For ${esc(a.deciders.join(' or ') || 'nobody yet')}, proposed ${fmtDate(a.date)}.</span></li>`).join('')}</ul>` : ''}
        </aside>
      </div>
    </div>`;
  }

  const optionTitle = (d, id) => ((d.options || []).find((o) => o.id === id) || {}).title || '';

  // ---------- decisions ----------

  function viewDecisions() {
    const open = D.decisions.filter((d) => d.status === 'open');
    let log = D.decisions.filter((d) => d.status !== 'open');
    if (state.filter === 'decisions') log = log.filter((d) => d.class === 'decide');
    if (state.filter === 'notices') log = log.filter((d) => d.class === 'notify');
    log = log.slice().sort((a, b) => b.id.localeCompare(a.id));
    const row = (d) => `
      <tr class="${d.effective}">
        <td class="no">${d.id}</td>
        <td class="what"><a href="#/decisions/${d.id}">${esc(d.title)}</a>
          <span class="sub">${esc(outcomeLine(d))}</span></td>
        <td class="when">${d.class === 'notify' ? esc(d.raisedBy) : esc(d.decidedBy || '')}</td>
        <td class="when">${fmtDate(d.decidedOn || d.raised)}</td>
        <td>${phaseTag(d)}</td>
      </tr>`;
    const btn = (key, label) => `<button data-act="filter" data-filter="${key}" aria-pressed="${state.filter === key}">${label}</button>`;
    return `<div class="page">
      <h1>Decisions</h1>
      <p class="lede">Questions that shape the system, who answers them, and what was answered. A decided decision is never edited: a later one supersedes it.</p>
      <h2>Waiting for a decision</h2>
      ${open.length ? `<table class="log"><thead><tr><th>No.</th><th>Question</th><th>For</th><th>Raised</th><th></th></tr></thead><tbody>
        ${open.map((d) => `<tr><td class="no">${d.id}</td>
          <td class="what"><a href="#/decisions/${d.id}">${esc(d.title)}</a><span class="sub">${esc(d.summary)}</span></td>
          <td class="when">${esc(d.decider)}</td><td class="when">${fmtDate(d.raised)}</td>
          <td>${(d.stale || []).length ? '<span class="tag look">Being revised</span>' : phaseTag(d)}</td></tr>`).join('')}
        </tbody></table>` : '<p class="empty">Nothing is waiting.</p>'}
      <h2>The log</h2>
      <div class="filters" role="group" aria-label="Show">${btn('all', 'Everything')}${btn('decisions', 'Decisions')}${btn('notices', 'Notices')}</div>
      ${log.length ? `<table class="log"><thead><tr><th>No.</th><th>What was settled</th><th>By</th><th>On</th><th>In the system</th></tr></thead><tbody>${log.map(row).join('')}</tbody></table>` : '<p class="empty">Nothing here yet.</p>'}
    </div>`;
  }

  function outcomeLine(d) {
    if (d.class === 'notify') return d.summary;
    if (d.effective === 'withdrawn') return 'Withdrawn before it was answered.';
    const chosen = optionTitle(d, d.decided);
    if (d.effective === 'superseded') return `${chosen}. Later superseded by ${d.supersededBy}.`;
    return chosen;
  }

  function changesList(changes, showState) {
    if (!changes || !changes.length) return '';
    return `<ul class="changes-list">${changes.map((c) => `
      <li class="${c.op}">${showState ? `<span class="state">${c.landed ? '<span class="tag built">Built</span>' : '<span class="tag planned">To build</span>'}</span>` : ''}
        <a href="#/ref/${enc(c.ref)}">${esc(c.text)}</a></li>`).join('')}</ul>`;
  }

  function viewDecision(id) {
    const d = decision(id);
    if (!d) return `<div class="page"><p class="empty">There is no decision ${esc(id)}. <a href="#/decisions">All decisions</a></p></div>`;
    const stale = (d.stale || []).length ? `<div class="banner"><p><b>${d.status === 'open' ? 'This question is being revised.' : 'This decision needs another look.'}</b> ${esc(d.stale.join(' '))}</p>
      <p>${d.status === 'open' ? 'It can be decided once the options have been checked against the change.' : `${esc(d.decider)} confirms that it still stands, or a new decision replaces it.`}</p></div>` : '';

    let body;
    if (d.class === 'notify') {
      body = `
        <div class="prose question">${d.whatChanged}</div>
        ${changesList(d.changes, false) ? `<h2>What changed in the system</h2><div class="prose">${changesList(d.changes, false)}</div>` : ''}
        <h2>Why</h2><div class="prose">${d.why}</div>
        ${d.notes ? `<h2>Notes</h2><div class="prose">${d.notes}</div>` : ''}`;
    } else {
      const options = d.options.map((o) => {
        const chosen = d.decided === o.id;
        const recommended = d.recommended === o.id;
        const dim = d.status === 'decided' && !chosen;
        const previewing = state.preview && state.preview.decision === d.id && state.preview.option === o.id;
        return `<div class="option${chosen ? ' chosen' : ''}${recommended ? ' recommended' : ''}${dim ? ' dim' : ''}">
          <div class="marks">${chosen ? '<span class="tag planned">Chosen</span>' : ''}${recommended ? '<span class="tag quiet">Recommended</span>' : ''}</div>
          <h3><span class="letter">${esc(o.id)}</span><span>${esc(o.title)}</span></h3>
          <div class="body prose">${o.body}</div>
          <div class="changes">
            <h4>${(o.changes || []).length ? 'What it changes in the system' : 'Changes nothing in the system'}</h4>
            ${changesList(o.changes, false)}
            ${d.status === 'open' && (o.changes || []).length ? `<div class="act"><button class="btn" data-act="preview" data-decision="${d.id}" data-option="${esc(o.id)}">${previewing ? 'Showing on the drawings' : 'Show on the drawings'}</button></div>` : ''}
          </div>
        </div>`;
      }).join('');
      body = `
        <div class="prose question">${d.question}</div>
        ${d.context ? `<h2>Background</h2><div class="prose">${d.context}</div>` : ''}
        <h2>The options</h2>
        <div class="options">${options}</div>
        <h2>Recommendation</h2>
        <div class="prose">${d.recommendation}</div>
        ${d.status === 'open' ? decideBox(d) : ''}
        ${d.status === 'decided' ? `
          <h2>Outcome</h2>
          <div class="prose"><p><b>${esc(optionTitle(d, d.decided))}</b>, decided by ${esc(d.decidedBy)} on ${fmtDate(d.decidedOn)}.</p>${d.outcome}</div>
          ${(d.changes || []).length ? `<h2>In the system</h2><div class="prose"><p>${progress(d)}${d.landed} of ${plural(d.changes.length, 'change', 'changes')} built.${d.phase === 'void' ? ' The rest will not be built: the decision was superseded first.' : ''}</p>${changesList(d.changes, d.phase !== 'void')}</div>` : ''}` : ''}
        ${d.status === 'withdrawn' ? `<h2>Outcome</h2><div class="prose">${d.outcome}</div>` : ''}
        ${d.notes ? `<h2>Notes</h2><div class="prose">${d.notes}</div>` : ''}`;
    }

    const related = [];
    const bases = [...(d.buildsOn || []).map((x) => decisionLink(x)), ...(d.buildsOnAdrs || []).map((x) => adrLink(x))];
    if (bases.length) related.push(['Builds on', bases.join('<br>')]);
    if ((d.supersedes || []).length) related.push(['Replaces', d.supersedes.map((x) => decisionLink(x)).join('<br>')]);
    if (d.supersededBy) related.push(['Replaced by', decisionLink(d.supersededBy)]);
    const laterOnes = D.decisions.filter((x) => (x.buildsOn || []).includes(d.id));
    if (laterOnes.length) related.push(['Built on by', laterOnes.map((x) => decisionLink(x.id)).join('<br>')]);
    if ((d.work || []).length) related.push(['Work that needs it', d.work.map((x) => workLink(x)).join('<br>')]);
    if ((d.impact || []).length) related.push(['Touches', `<span class="chips">${d.impact.map((r) => refLink(r, elementLabel(r))).join('')}</span>`]);
    related.push(['Raised', `${fmtDate(d.raised)} by ${esc(d.raisedBy)}`]);
    related.push(['File', fileLink(d.file)]);

    return `<div class="page narrow">
      <a class="crumb" href="#/decisions">All decisions</a>
      <div class="dhead"><span class="no">${d.id}</span><span>${esc(statusText(d))}</span>${phaseTag(d)}</div>
      <h1>${esc(d.title)}</h1>
      ${stale}
      ${body}
      <h2>For the record</h2>
      <dl class="facts">${related.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>
    </div>`;
  }

  const decisionLink = (id) => { const x = decision(id); return `<a href="#/decisions/${esc(id)}">${esc(id)} ${esc(x ? x.title : '')}</a>`; };
  const adrLink = (id) => { const x = adr(id); return `<a href="#/adrs/${esc(id)}">ADR ${esc(id)} ${esc(x ? x.title : '')}</a>`; };

  // ---------- technical decisions (ADRs) ----------

  function adrStatusText(a) {
    switch (a.effective) {
      case 'proposed': return `Proposed, waiting for ${a.deciders.join(' or ') || 'a decider to be named'}`;
      case 'accepted': return 'Accepted';
      case 'rejected': return 'Rejected';
      case 'superseded': return `Superseded by ADR ${a.supersededBy}`;
    }
    return a.effective;
  }

  function adrTag(a) {
    switch (a.effective) {
      case 'proposed': return '<span class="tag drafted">Proposed</span>';
      case 'accepted': return '<span class="tag built">Accepted</span>';
      case 'rejected': return '<span class="tag quiet">Rejected</span>';
      case 'superseded': return '<span class="tag quiet">Superseded</span>';
    }
    return '';
  }

  function viewADRs() {
    const list = (D.adrs || []);
    const proposed = list.filter((a) => a.status === 'proposed');
    const settled = list.filter((a) => a.status !== 'proposed').slice().sort((a, b) => b.id.localeCompare(a.id));
    return `<div class="page">
      <h1>Technical decisions</h1>
      <p class="lede">How the system is built, and why: the engineering choices behind it, written by the people who build it. Each one is accepted or rejected by a named person, and never edited afterwards: a later one replaces it.</p>
      <h2>Waiting for a decision</h2>
      ${proposed.length ? `<table class="log"><thead><tr><th>No.</th><th>Proposal</th><th>For</th><th>Proposed</th><th></th></tr></thead><tbody>
        ${proposed.map((a) => `<tr><td class="no">${a.id}</td>
          <td class="what"><a href="#/adrs/${a.id}">${esc(a.title)}</a><span class="sub">${esc(a.summary)}</span></td>
          <td class="when">${esc(a.deciders.join(', ') || 'Nobody yet')}</td><td class="when">${fmtDate(a.date)}</td>
          <td>${adrTag(a)}</td></tr>`).join('')}
        </tbody></table>` : '<p class="empty">Nothing is waiting.</p>'}
      <h2>The record</h2>
      ${settled.length ? `<table class="log"><thead><tr><th>No.</th><th>What was settled</th><th>By</th><th>On</th><th></th></tr></thead><tbody>
        ${settled.map((a) => `<tr class="${a.effective}"><td class="no">${a.id}</td>
          <td class="what"><a href="#/adrs/${a.id}">${esc(a.title)}</a><span class="sub">${esc(a.summary)}</span></td>
          <td class="when">${esc(a.decidedBy || '')}</td><td class="when">${fmtDate(a.decidedOn || a.date)}</td>
          <td>${adrTag(a)}</td></tr>`).join('')}
        </tbody></table>` : '<p class="empty">Nothing here yet.</p>'}
    </div>`;
  }

  function viewADR(id) {
    const a = adr(id);
    if (!a) return `<div class="page"><p class="empty">There is no technical decision ${esc(id)}. <a href="#/adrs">All technical decisions</a></p></div>`;
    const related = [];
    if ((a.supersedes || []).length) related.push(['Replaces', a.supersedes.map((x) => adrLink(x)).join('<br>')]);
    if (a.supersededBy) related.push(['Replaced by', adrLink(a.supersededBy)]);
    if ((a.decisions || []).length) related.push(['Decisions built on it', a.decisions.map((x) => decisionLink(x)).join('<br>')]);
    related.push(['Deciders', esc(a.deciders.join(', ') || 'Nobody yet')]);
    if (a.decidedBy) related.push([cap(a.status), `${fmtDate(a.decidedOn)} by ${esc(a.decidedBy)}`]);
    if (a.note) related.push(['Note', esc(a.note)]);
    related.push(['Proposed', fmtDate(a.date)]);
    related.push(['File', fileLink(a.file)]);
    return `<div class="page narrow">
      <a class="crumb" href="#/adrs">All technical decisions</a>
      <div class="dhead"><span class="no">${a.id}</span><span>${esc(adrStatusText(a))}</span>${adrTag(a)}</div>
      <h1>${esc(a.title)}</h1>
      ${a.status === 'proposed' ? adrDecideBox(a) : ''}
      <div class="prose">${a.html}</div>
      <h2>For the record</h2>
      <dl class="facts">${related.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>
    </div>`;
  }

  // Accepting or rejecting an ADR is written to the repository like any other
  // decision, and only from a copy a person runs with `accord serve`.
  function adrDecideBox(a) {
    const key = 'adr:' + a.id;
    if (!a.ready) {
      return `<div class="decide howto"><h2>Not ready to be decided</h2><p>${a.deciders.length ? 'Something about this proposal has to be put right first.' : 'It names nobody who decides it yet.'} ${D.problems ? '<a href="#/problems">See what</a>.' : ''}</p></div>`;
    }
    if (D.mode !== 'local' || !D.canDecide) {
      return `<div class="decide howto"><h2>How ${esc(a.deciders.join(' or '))} decides</h2>
        <p>Deciding writes to the project's repository, so it is done from a copy of it. Either of these records the outcome:</p>
        <pre><code>accord serve                       # then decide on this page
accord decide adr:${esc(a.id)} accept           # or reject, straight from the terminal</code></pre>
        <p class="muted small">The file is ${fileLink(a.file)}. Once decided it cannot be edited, only replaced by a later one.</p></div>`;
    }
    const f = state.deciding[key] || (state.deciding[key] = { option: '', note: '', sure: false, error: '', busy: false, by: a.deciders[0] });
    const who = a.deciders.length === 1 ? esc(a.deciders[0]) : 'the decider chosen above';
    return `<form class="decide" data-form="decide" data-decision="${key}">
      <h2>Decide</h2>
      <p class="muted">For ${esc(a.deciders.join(' or '))}. The outcome is written to the repository and cannot be edited afterwards, only replaced by a later technical decision.</p>
      ${a.deciders.length > 1 ? `<label for="by-${a.id}">You are</label><select id="by-${a.id}" name="by">${a.deciders.map((n) => `<option${f.by === n ? ' selected' : ''}>${esc(n)}</option>`).join('')}</select>` : `<input type="hidden" name="by" value="${esc(a.deciders[0])}">`}
      <label>Your decision</label>
      <label class="choice"><input type="radio" name="option" value="accept"${f.option === 'accept' ? ' checked' : ''}> <span>Accept it</span></label>
      <label class="choice"><input type="radio" name="option" value="reject"${f.option === 'reject' ? ' checked' : ''}> <span>Reject it</span></label>
      <label for="note-${a.id}">A sentence for the record <span class="muted" style="font-weight:400">(optional: why, or on what condition)</span></label>
      <textarea id="note-${a.id}" name="note" rows="2">${esc(f.note)}</textarea>
      <label class="choice" style="margin-top:.9rem"><input type="checkbox" name="sure"${f.sure ? ' checked' : ''}> <span>I am ${who} and this is my decision.</span></label>
      <div class="row"><button class="btn primary" type="submit"${f.busy ? ' disabled' : ''}>Record the decision</button>${f.error ? `<span class="err">${esc(f.error)}</span>` : ''}</div>
    </form>`;
  }

  function fileLink(file) {
    if (!D.project.repoUrl) return `<code>${esc(file)}</code>`;
    return `<a href="${esc(D.project.repoUrl)}/blob/${enc(D.project.branch || 'main')}/${file.split('/').map(enc).join('/')}"><code>${esc(file)}</code></a>`;
  }

  // Deciding is the one thing a person writes through this page, and only when
  // they run it themselves with `accord serve`. A hosted copy explains how.
  function decideBox(d) {
    if (!d.ready) {
      return `<div class="decide howto"><h2>Not ready to be decided</h2><p>Something about this decision has to be put right first. ${D.problems ? '<a href="#/problems">See what</a>.' : ''}</p></div>`;
    }
    if (D.mode !== 'local' || !D.canDecide) {
      return `<div class="decide howto"><h2>How ${esc(d.decider)} decides</h2>
        <p>Deciding writes to the project's repository, so it is done from a copy of it. Either of these records the choice:</p>
        <pre><code>accord serve                 # then choose on this page
accord decide ${esc(d.id)} ${esc(d.recommended)}          # or straight from the terminal</code></pre>
        <p class="muted small">The file is ${fileLink(d.file)}. Once decided it cannot be edited, only replaced by a later decision.</p></div>`;
    }
    const f = state.deciding[d.id] || (state.deciding[d.id] = { option: '', note: '', sure: false, error: '', busy: false });
    return `<form class="decide" data-form="decide" data-decision="${d.id}">
      <h2>Decide</h2>
      <p class="muted">For ${esc(d.decider)}. The choice is written to the repository and cannot be edited afterwards, only replaced by a later decision.</p>
      <label>Your choice</label>
      ${d.options.map((o) => `<label class="choice"><input type="radio" name="option" value="${esc(o.id)}"${f.option === o.id ? ' checked' : ''}> <span><span class="mono">${esc(o.id)}</span> ${esc(o.title)}${d.recommended === o.id ? ' <span class="muted">(recommended)</span>' : ''}</span></label>`).join('')}
      <label for="note-${d.id}">A sentence for the record <span class="muted" style="font-weight:400">(optional: why, or on what condition)</span></label>
      <textarea id="note-${d.id}" name="note" rows="2">${esc(f.note)}</textarea>
      <label class="choice" style="margin-top:.9rem"><input type="checkbox" name="sure"${f.sure ? ' checked' : ''}> <span>I am ${esc(d.decider)} and this is my decision.</span></label>
      <div class="row"><button class="btn primary" type="submit"${f.busy ? ' disabled' : ''}>Record the decision</button>${f.error ? `<span class="err">${esc(f.error)}</span>` : ''}</div>
    </form>`;
  }

  async function submitDecision(form) {
    const id = form.dataset.decision;
    const f = state.deciding[id];
    const data = new FormData(form);
    f.option = data.get('option') || '';
    f.note = data.get('note') || '';
    f.sure = !!data.get('sure');
    if (data.get('by')) f.by = data.get('by');
    f.error = '';
    if (!f.option) f.error = 'Choose an option first.';
    else if (!f.sure) f.error = 'Tick the box to confirm that the decision is yours.';
    if (f.error) { render(); return; }
    f.busy = true; render();
    try {
      const res = await fetch('api/decide', { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Accord': '1' }, body: JSON.stringify({ id, option: f.option, by: f.by || decision(id).decider, note: f.note }) });
      const out = await res.json();
      if (!res.ok) throw new Error(out.error || 'The decision was not recorded.');
      delete state.deciding[id];
      await reload();
    } catch (err) {
      f.busy = false; f.error = err.message; render();
    }
  }

  // ---------- drawings ----------

  const MARKERS = `<defs>
    <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 z"/></marker>
    <marker id="arrow-planned" class="m-planned" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 z"/></marker>
    <marker id="arrow-drafted" class="m-drafted" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="8" markerHeight="8" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 z"/></marker>
    <marker id="arrow-rel" class="m-rel" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse"><path d="M0 1 L10 5 L0 9 z"/></marker>
  </defs>`;

  const markerFor = (ov) => (ov && / is-planned/.test(ov.cls) && !/op-change/.test(ov.cls) ? 'arrow-planned' : ov && / is-drafted/.test(ov.cls) && !/op-change/.test(ov.cls) ? 'arrow-drafted' : 'arrow');

  // The revision mark: a small triangle with the decision's number, placed
  // next to what the decision changes. Clicking it opens the decision.
  function rev(x, y, pend) {
    return pend.map((p, i) => {
      const w = 46;
      const tx = x + i * (w + 4);
      return `<g class="rev ${p.phase}" data-go="/decisions/${p.decision}" transform="translate(${tx},${y})" role="link" tabindex="0" aria-label="Decision ${p.decision}, ${p.phase}">
        <title>${p.phase === 'planned' ? 'Decided, not built yet' : 'Proposed, not decided'}: decision ${p.decision}</title>
        <path d="M0 8 L6 -3 L12 8 z"/><text x="16" y="7">${p.decision}</text></g>`;
    }).join('');
  }

  const flag = (x, y, title) => `<g class="flag" transform="translate(${x},${y})"><title>${esc(title)}</title><circle r="8"/><text text-anchor="middle" y="4">!</text></g>`;

  function attention(ref) {
    const el = D.elements[ref];
    if (!el) return '';
    return [...(el.stale || []), ...(el.unaccounted || []).map((u) => `It ${u}, and no decision or notice accounts for it.`)].join(' ');
  }

  function drawModel() {
    const m = D.model;
    let out = '';
    const shown = new Set();
    const boxes = [];
    for (const e of m.entities) {
      const ov = overlay(e);
      const box = m.layout.nodes[e.ref];
      if (!ov || !box) continue;
      shown.add(e.ref);
      let rows = '';
      let marks = '';
      let last = 0;
      e.fields.forEach((f, i) => {
        const fo = overlay(f);
        if (!fo) return;
        shown.add(f.ref);
        last = i + 1;
        const y = m.headerH + i * m.rowH;
        const type = (f.type || '') + (f.nullable ? '?' : '');
        rows += `<g class="row${fo.cls}${state.selected === f.ref ? ' selected' : ''}" data-ref="${esc(f.ref)}" transform="translate(0,${y})" tabindex="0" role="button" aria-label="Field ${esc(f.name)}">
          <rect class="hit" x="1" width="${box.w - 2}" height="${m.rowH}"/>
          <text class="fname${f.key ? ' key' : ''}" x="14" y="${m.rowH / 2 + 4.5}">${esc(f.name)}</text>
          <text class="ftype" x="${box.w - 14}" y="${m.rowH / 2 + 4.5}" text-anchor="end">${esc(type)}</text></g>`;
        if (fo.pend.length) marks += rev(box.x + box.w + 8, box.y + y + m.rowH / 2 - 3, fo.pend);
        const warn = attention(f.ref);
        if (warn) marks += flag(box.x - 12, box.y + y + m.rowH / 2, warn);
      });
      if (ov.pend.length) marks += rev(box.x + 2, box.y - 12, ov.pend);
      const warn = attention(e.ref);
      if (warn) marks += flag(box.x + box.w, box.y, warn);
      boxes.push(`<g class="entity${ov.cls}${state.selected === e.ref ? ' selected' : ''}" data-ref="${esc(e.ref)}" transform="translate(${box.x},${box.y})" tabindex="0" role="button" aria-label="${esc(e.kind || 'table')} ${esc(e.name)}">
        <rect class="box" width="${box.w}" height="${m.headerH + Math.max(last, 1) * m.rowH + 8}" rx="3"/>
        <path class="head" d="M0 ${m.headerH} H${box.w}"/>
        <text class="schema" x="14" y="16">${esc(e.schema)}</text>
        <text class="table" x="14" y="33">${esc(e.table)}</text>
        ${e.kind === 'view' ? `<text class="kind" x="${box.w - 14}" y="16" text-anchor="end">view</text>` : ''}
        ${rows}</g>${marks}`);
    }
    for (const r of m.relations) {
      const fromOwner = r.kind === 'key' ? r.from.replace(/^field:/, 'entity:').replace(/\.[^.]+$/, '') : r.from;
      const toOwner = r.kind === 'key' ? r.to.replace(/^field:/, 'entity:').replace(/\.[^.]+$/, '') : r.to;
      if (!shown.has(fromOwner) || !shown.has(toOwner)) continue;
      if (r.kind === 'key' && (!shown.has(r.from) || !shown.has(r.to))) continue;
      const ov = overlay(r) || { cls: '' };
      const cls = ov.cls.replace(' ghost', '');
      const title = r.kind === 'key' ? `${elementLabel(r.from)} points at ${elementLabel(r.to)}` : `${elementLabel(r.from)} reads ${elementLabel(r.to)}`;
      out += `<path class="rel ${r.kind}${cls}" d="${r.path}" marker-start="url(#${/is-planned/.test(cls) ? 'arrow-planned' : /is-drafted/.test(cls) ? 'arrow-drafted' : 'arrow-rel'})"><title>${esc(title)}</title></path>`;
    }
    return { svg: MARKERS + out + boxes.join(''), w: m.layout.w, h: m.layout.h };
  }

  function drawChart(c) {
    const area = (s) => { const b = c.layout.nodes[s.ref]; return b ? b.w * b.h : 0; };
    const shown = new Set();
    let frames = '', leaves = '', edges = '', labels = '', marks = '';
    for (const s of c.states.slice().sort((a, b) => area(b) - area(a))) {
      const ov = overlay(s);
      const b = c.layout.nodes[s.ref];
      if (!ov || !b) continue;
      shown.add(s.id);
      const sel = state.selected === s.ref ? ' selected' : '';
      if (s.compound) {
        frames += `<g class="state compound${ov.cls}${sel}" data-ref="${esc(s.ref)}" transform="translate(${b.x},${b.y})" tabindex="0" role="button" aria-label="State ${esc(s.label)}">
          <rect class="box" width="${b.w}" height="${b.h}" rx="12"/><text x="14" y="20">${esc(s.label)}</text></g>`;
      } else {
        leaves += `<g class="state ${esc(s.kind)}${ov.cls}${sel}" data-ref="${esc(s.ref)}" transform="translate(${b.x},${b.y})" tabindex="0" role="button" aria-label="State ${esc(s.label)}">
          <title>${esc(s.description || s.label)}</title>
          <rect class="box" width="${b.w}" height="${b.h}" rx="10"/>
          ${s.kind === 'final' ? `<rect class="inner" x="4" y="4" width="${b.w - 8}" height="${b.h - 8}" rx="7"/>` : ''}
          <text x="${b.w / 2}" y="${b.h / 2 + 5}" text-anchor="middle">${esc(s.label)}</text></g>`;
      }
      if (ov.pend.length) marks += rev(b.x + b.w - 30, b.y - 11, ov.pend);
      const warn = attention(s.ref);
      if (warn) marks += flag(b.x, b.y, warn);
    }
    if (c.start && shown.has(c.initial)) {
      edges += `<circle class="start" cx="${c.start.x + c.start.w / 2}" cy="${c.start.y + c.start.h / 2}" r="6"/><path class="edge" d="${c.startPath}" marker-end="url(#arrow)"/>`;
    }
    for (const t of c.transitions) {
      const ov = overlay(t);
      if (!ov || !(t.paths || []).length || !shown.has(t.from)) continue;
      if (!(t.to || '').split(' ').every((x) => shown.has(x))) continue;
      const sel = state.selected === t.ref ? ' selected' : '';
      const marker = markerFor(ov);
      let label = '';
      if (t.labelAt) {
        const l = t.labelAt;
        // The box has room for the text and, beside it, for the revision marks.
        const marked = [...new Map(ov.pend.map((p) => [p.decision, p])).values()];
        const tw = t.labelText || l.w;
        const used = tw + marked.length * 50;
        const x0 = l.x + (l.w - used) / 2;
        label = `<g class="tlabel" transform="translate(${x0},${l.y})"><rect width="${used}" height="${l.h}" rx="3"/><text x="${tw / 2}" y="${l.h / 2 + 4.5}" text-anchor="middle">${esc(t.label)}</text></g>`;
        if (marked.length) marks += rev(x0 + tw, l.y + l.h / 2 - 3, marked);
      }
      edges += `<g class="transition${ov.cls}${sel}" data-ref="${esc(t.ref)}" tabindex="0" role="button" aria-label="${esc(elementLabel(t.ref))}">
        <title>${esc(t.description || elementLabel(t.ref))}</title>
        ${t.paths.map((p) => `<path class="hit" d="${p}"/><path class="edge" d="${p}" marker-end="url(#${marker})"/>`).join('')}</g>`;
      labels += label ? `<g class="transition${ov.cls}${sel}" data-ref="${esc(t.ref)}">${label}</g>` : '';
    }
    return { svg: MARKERS + frames + edges + leaves + labels + marks, w: c.layout.w, h: c.layout.h };
  }

  function legend() {
    const has = (phase) => Object.values(D.model.entities).some((e) => anyPending(e, phase)) || D.charts.some((c) => [...c.states, ...c.transitions].some((x) => (x.pending || []).some((p) => p.phase === phase))) || D.api.endpoints.some((e) => (e.pending || []).some((p) => p.phase === phase));
    return `<div class="legend" role="group" aria-label="Layers of the drawing">
      <span><span class="swatch"></span> Today</span>
      <label title="Decided, not built yet"><input type="checkbox" data-layer="planned"${state.layers.planned ? ' checked' : ''}${has('planned') ? '' : ' disabled'}><span class="swatch planned"></span> Planned</label>
      <label title="Proposed by a decision that is still open"><input type="checkbox" data-layer="drafted"${state.layers.drafted ? ' checked' : ''}${has('drafted') ? '' : ' disabled'}><span class="swatch drafted"></span> Drafted</label>
    </div>`;
  }
  const anyPending = (e, phase) => (e.pending || []).some((p) => p.phase === phase) || (e.fields || []).some((f) => (f.pending || []).some((p) => p.phase === phase));

  function previewBar() {
    if (!state.preview) return '';
    const d = decision(state.preview.decision);
    if (!d) return '';
    return `<div class="banner preview"><span>Drawing option <b>${esc(state.preview.option)}</b> of <a href="#/decisions/${d.id}">${d.id} ${esc(d.title)}</a>: ${esc(optionTitle(d, state.preview.option))}</span><button class="btn" data-act="unpreview">Back to the recommended option</button></div>`;
  }

  function board(key, title, sub, tabs, drawing) {
    const bar = previewBar();
    return `<div class="board${bar ? ' with-bar' : ''}">
      ${bar}
      <div class="canvas-wrap">
        <svg class="canvas" data-canvas="${esc(key)}" data-w="${drawing.w}" data-h="${drawing.h}" role="img" aria-label="${esc(title)}"><g class="viewport">${drawing.svg}</g></svg>
        <div class="board-head">
          <div class="board-title"><h1>${esc(title)}</h1><p>${sub}</p>${tabs}</div>
          ${legend()}
        </div>
        <div class="zoom"><button data-act="zoom" data-dir="-1" aria-label="Zoom out">−</button><button data-act="zoom" data-dir="0" aria-label="Fit the drawing">Fit</button><button data-act="zoom" data-dir="1" aria-label="Zoom in">+</button></div>
        <div class="hint">Drag to move. Pinch or Ctrl and scroll to zoom. Click anything for its details.</div>
      </div>
      ${inspector()}
    </div>`;
  }

  function viewModel() {
    const n = D.model.entities.filter((e) => !e.ghost).length;
    return board('model', 'Data model', `${plural(n, 'table or view', 'tables and views')}. What the system keeps track of.`, '', drawModel());
  }

  function viewProcess(name) {
    const c = D.charts.find((x) => x.name === name) || D.charts[0];
    if (!c) return '<div class="page"><p class="empty">This project has no processes drawn yet.</p></div>';
    const tabs = D.charts.length > 1 ? `<div class="tabs">${D.charts.map((x) => `<a href="#/processes/${enc(x.name)}"${x === c ? ' aria-current="page"' : ''}>${esc(cap(x.title))}</a>`).join('')}</div>` : '';
    return board('chart:' + c.name, cap(c.title) + ' process', `The steps a ${esc(c.title)} goes through, and what moves it from one to the next.`, tabs, drawChart(c));
  }

  // ---------- the title block ----------

  function inspector() {
    const ref = state.selected;
    const el = ref && D.elements[ref];
    if (!el) return '';
    const a = el.attrs || {};
    const item = findItem(ref);
    const facts = [];
    const name = ref.slice(ref.indexOf(':') + 1);
    if (el.kind === 'field') {
      facts.push(['Type', `<code>${esc(a.type || '')}</code>`]);
      facts.push(['Required', a.nullable === 'true' ? 'No, it may be empty' : 'Yes']);
      if (a.key) facts.push(['Key', 'Identifies the row']);
      if (a.default) facts.push(['Starts as', `<code>${esc(a.default)}</code>`]);
      if (a.references) facts.push(['Points at', refLink('field:' + a.references, a.references)]);
    } else if (el.kind === 'entity') {
      facts.push(['Kind', a.kind === 'view' ? 'A view: a window onto other tables' : 'A table']);
    } else if (el.kind === 'state') {
      facts.push(['Kind', a.kind === 'final' ? 'An end state: nothing happens after it' : a.kind === 'parallel' ? 'Several things at once' : 'A state']);
      if (a.entry) facts.push(['On entering', `<code>${esc(a.entry)}</code>`]);
      if (a.exit) facts.push(['On leaving', `<code>${esc(a.exit)}</code>`]);
    } else if (el.kind === 'transition' && item) {
      facts.push(['From', refLink(stateRef(ref, item.from), cap(item.from.replace(/_/g, ' ')))]);
      if (item.to) facts.push(['To', item.to.split(' ').map((t) => refLink(stateRef(ref, t), cap(t.replace(/_/g, ' ')))).join(', ')]);
      if (item.event) facts.push(['When', `<code>${esc(item.event)}</code>`]);
      if (a.cond) facts.push(['Only if', `<code>${esc(a.cond)}</code>`]);
    } else if (el.kind === 'endpoint' && item) {
      if (item.request) facts.push(['Takes', `<code>${esc(item.request)}</code>`]);
      for (const r of item.responses || []) facts.push([`Answers ${esc(r.code)}`, `${r.body && r.body.type ? `<code>${esc(r.body.type)}</code> ` : ''}${esc(r.description || '')}`]);
      if (item.deprecated) facts.push(['Status', 'Deprecated']);
    }

    const pend = ((item && item.pending) || []).slice().sort((x, y) => (x.phase === y.phase ? 0 : x.phase === 'planned' ? -1 : 1));
    const pendHtml = pend.length ? `<h3>Changes on the way</h3><ul>${pend.map((p) => {
      const d = decision(p.decision);
      const to = Object.entries(p.to || {}).map(([k, v]) => `${esc(k)}: ${v === '' ? 'removed' : esc(v)}`).join('; ');
      const what = p.op === 'add' ? 'Would be added' : p.op === 'remove' ? 'Would be removed' : 'Would change';
      const whatPlanned = p.op === 'add' ? 'Will be added' : p.op === 'remove' ? 'Will be removed' : 'Will change';
      return `<li><span class="tag ${p.phase}">${p.phase === 'planned' ? 'Planned' : 'Drafted'}</span> <a href="#/decisions/${p.decision}">${p.decision} ${esc(d ? d.title : '')}</a>
        <span class="sub">${p.phase === 'planned' ? whatPlanned : `${what} by option ${esc(p.option)}${p.recommended ? ' (recommended)' : ''}`}${to && p.op !== 'add' ? `: ${to}` : ''}</span></li>`;
    }).join('')}</ul>` : '';

    const decisions = (el.decisions || []).map(decision).filter((d) => d && d.effective !== 'withdrawn');
    const decHtml = decisions.length ? `<h3>Decisions about it</h3><ul>${decisions.slice().reverse().map((d) => `
      <li><a href="#/decisions/${d.id}">${d.id} ${esc(d.title)}</a><span class="sub">${esc(d.class === 'notify' ? 'Notice' : statusText(d))}${d.decidedOn ? ', ' + fmtDate(d.decidedOn) : ''}</span></li>`).join('')}</ul>` : '';

    const docs = (el.docs || []).map((s) => D.docs.find((x) => x.slug === s)).filter(Boolean);
    const docHtml = docs.length ? `<h3>Explained in the guide</h3><ul>${docs.map((p) => `<li><a href="#/guide/${enc(p.slug)}">${esc(p.title)}</a></li>`).join('')}</ul>` : '';

    let parts = '';
    if (el.kind === 'entity' && item) {
      parts = `<h3>Fields</h3><ul class="rows">${item.fields.filter((f) => overlay(f)).map((f) => `<li><button class="linkish" data-select="${esc(f.ref)}">${esc(f.name)}</button><span class="mono">${esc(f.type || '')}${f.nullable ? '?' : ''}</span></li>`).join('')}</ul>`;
    }
    if (el.kind === 'endpoint' && item && (item.params || []).length) {
      parts = `<h3>Parameters</h3><ul class="rows">${item.params.map((p) => `<li><span>${esc(p.name)}${p.required ? '' : ' <span class="muted">(optional)</span>'}${p.description ? `<span class="sub">${esc(p.description)}</span>` : ''}</span><span class="mono">${esc(p.in)}<br>${esc(p.type || '')}</span></li>`).join('')}</ul>`;
    }

    const deps = (el.dependsOn || []).map((d) => `<li>${refLink(d.ref, elementLabel(d.ref))}${d.changed ? ' <span class="tag look">Changed</span>' : ''}${d.why ? `<span class="sub">${esc(cap(d.why))}</span>` : ''}</li>`).join('');
    const needed = (el.neededBy || []).map((r) => `<li>${refLink(r, elementLabel(r))}</li>`).join('');
    const depHtml = (deps ? `<h3>Has to be checked when these change</h3><ul>${deps}</ul>` : '') + (needed ? `<h3>When this changes, these are checked</h3><ul>${needed}</ul>` : '');

    const warn = attention(ref);
    const title = el.kind === 'endpoint' ? `<span class="mono">${esc(el.label)}</span>` : el.kind === 'field' ? esc(name.split('.').pop()) : el.kind === 'entity' ? esc(name) : el.kind === 'transition' ? esc(el.label) : esc(cap(el.label));
    const where = el.kind === 'field' ? ` of ${refLink(ref.replace(/^field:/, 'entity:').replace(/\.[^.]+$/, ''), name.replace(/\.[^.]+$/, ''))}` : '';
    const desc = a.description || (el.kind === 'endpoint' ? a.summary : '');
    return `<aside class="inspector" aria-label="Details">
      <button class="close" data-act="deselect" aria-label="Close the details">×</button>
      <p class="kind">${kindWord[el.kind] || ''}${where}${el.ghost ? ' <span class="tag quiet">Not in the system yet</span>' : ''}</p>
      <h2>${title}</h2>
      ${el.kind === 'endpoint' && a.summary && a.description ? `<p class="desc"><b>${esc(a.summary)}</b></p>` : ''}
      ${desc ? `<p class="desc">${esc(desc)}</p>` : ''}
      ${warn ? `<p class="note">${esc(warn)}</p>` : ''}
      ${facts.length ? `<dl class="facts">${facts.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>` : ''}
      ${pendHtml}${parts}${decHtml}${docHtml}${depHtml}
      <p class="refline" title="How to refer to this in a decision or a page">${esc(ref)}</p>
    </aside>`;
  }

  const stateRef = (transitionRef, id) => 'state:' + transitionRef.slice('transition:'.length).split('/')[0] + '/' + id;

  function findItem(ref) {
    const kind = ref.slice(0, ref.indexOf(':'));
    if (kind === 'entity') return D.model.entities.find((e) => e.ref === ref);
    if (kind === 'field') { for (const e of D.model.entities) { const f = e.fields.find((x) => x.ref === ref); if (f) return f; } }
    if (kind === 'chart') return D.charts.find((c) => c.ref === ref);
    if (kind === 'state') { for (const c of D.charts) { const s = c.states.find((x) => x.ref === ref); if (s) return s; } }
    if (kind === 'transition') { for (const c of D.charts) { const t = c.transitions.find((x) => x.ref === ref); if (t) return t; } }
    if (kind === 'endpoint') return D.api.endpoints.find((e) => e.ref === ref);
    return null;
  }

  // ---------- API ----------

  function viewAPI() {
    const groups = new Map();
    for (const e of D.api.endpoints) {
      const ov = overlay(e);
      if (!ov) continue;
      const key = (e.tags && e.tags[0]) || (e.ghost ? 'Not built yet' : e.path.split('/')[1] || 'general');
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push([e, ov]);
    }
    const sections = [...groups.entries()].map(([name, list]) => `<section class="group"><h2>${esc(name.replace(/[()]/g, '').replace(/[_-]/g, ' '))}</h2>
      <ul class="endpoints">${list.map(([e, ov]) => `<li class="${ov.cls.trim()}${state.selected === e.ref ? ' selected' : ''}">
        <button data-select="${esc(e.ref)}"><span class="method">${esc(e.method)}</span><span class="path">${esc(e.path)}</span><span class="sum">${esc(e.summary || '')}</span>
        <span>${ov.pend.map((p) => `<span class="tag ${p.phase}">${p.phase === 'planned' ? 'Planned' : 'Drafted'} ${p.decision}</span>`).join(' ')}${attention(e.ref) ? ' <span class="tag look">Look again</span>' : ''}</span></button></li>`).join('')}
      </ul></section>`).join('');
    const schemas = D.api.schemas.length ? `<h2>What is sent back and forth</h2><div class="schemas">${D.api.schemas.map((s) => `<div class="schema"><h3>${esc(s.name)}</h3>${s.description ? `<p class="muted small">${esc(s.description)}</p>` : ''}
      <table>${(s.properties || []).map((p) => `<tr><td>${esc(p.name)}${p.required ? '' : '?'}</td><td>${esc(p.type || '')}</td><td>${esc(p.description || '')}</td></tr>`).join('')}</table></div>`).join('')}</div>` : '';
    const bar = previewBar();
    return `<div class="api${bar ? ' with-bar' : ''}">${bar}<div class="scroll"><div class="page">
      <div style="display:flex;gap:1rem;align-items:flex-start;flex-wrap:wrap">
        <div><h1>${esc(D.api.title || 'API')}</h1>
        <p class="lede">${esc(D.api.description || 'What other software can ask the system to do.')}</p></div>
        ${legend()}
      </div>
      ${sections || '<p class="empty">No endpoints.</p>'}
      ${schemas}
      <p class="muted small" style="margin-top:2.5rem">${esc([D.api.spec, D.api.version && 'version ' + D.api.version].filter(Boolean).join(', '))}${D.api.file ? ` from ${fileLink(D.api.file)}` : ''}</p>
    </div></div>${inspector()}</div>`;
  }

  // ---------- guide ----------

  function viewGuide(slug) {
    const doc = D.docs.find((d) => d.slug === slug) || D.docs[0];
    if (!doc) return '<div class="page"><p class="empty">There are no guide pages yet. They live in <code>accord/docs</code>.</p></div>';
    const covers = (doc.covers || []).filter((r) => D.elements[r]);
    return `<div class="guide">
      <nav aria-label="Guide pages"><ol>${D.docs.map((d) => `<li><a href="#/guide/${enc(d.slug)}"${d === doc ? ' aria-current="page"' : ''}>${esc(d.title)}</a></li>`).join('')}</ol></nav>
      <article>
        <h1>${esc(doc.title)}</h1>
        ${doc.summary ? `<p class="lede">${esc(doc.summary)}</p>` : ''}
        ${(doc.stale || []).length ? `<div class="banner"><p><b>This page is being brought up to date.</b> ${esc(doc.stale.join(' '))}</p></div>` : ''}
        <div class="prose">${doc.html}</div>
        ${covers.length ? `<div class="about"><p class="muted small">This page describes these parts of the system. When one of them changes, the page is checked again.</p>
          <p class="chips">${covers.map((r) => refLink(r, (kindWord[D.elements[r].kind] || '') + ' ' + D.elements[r].label)).join('')}</p></div>` : ''}
      </article>
    </div>`;
  }

  // ---------- work ----------

  // Work items: what is being built, and in what order. The number is the
  // order. Only a person makes an item ready, and says when it is done.
  const workItem = (id) => (D.work || []).find((w) => w.id === id);
  const workLink = (id) => { const w = workItem(id); return `<a href="#/work/${esc(id)}">${esc(id)} ${esc(w ? w.title : '')}</a>`; };
  const workHeads = { doing: 'Being built', review: 'Built, waiting for review', ready: 'Ready to build', draft: 'Drafts, waiting to be made ready', done: 'Done', dropped: 'Dropped' };
  const workWord = { draft: 'Draft', ready: 'Ready to build', doing: 'Being built', review: 'Waiting for review', done: 'Done', dropped: 'Dropped' };

  function workTags(w) {
    return (w.blocked ? '<span class="tag look">Blocked</span> ' : '') + (w.problem ? '<span class="tag quiet">To put right</span>' : '');
  }

  function needsLine(w) {
    return (w.needs || []).map((n) => `${decisionLink(n.id)}${n.waiting ? ` <span class="muted">(${esc(n.effective)})</span>` : ''}`).join('<br>');
  }

  function viewWork() {
    const sections = ['doing', 'review', 'ready', 'draft', 'done', 'dropped'].map((status) => {
      const list = D.work.filter((w) => w.status === status);
      if (!list.length) return '';
      return `<h2>${workHeads[status]}</h2>
        <table class="log"><thead><tr><th>No.</th><th>What</th><th>Needs</th><th></th></tr></thead><tbody>
        ${list.map((w) => `<tr><td class="no">${w.id}</td>
          <td class="what"><a href="#/work/${w.id}">${esc(w.title)}</a><span class="sub">${esc(w.summary || '')}</span></td>
          <td class="when">${needsLine(w)}</td><td>${workTags(w)}</td></tr>`).join('')}
        </tbody></table>`;
    }).join('');
    return `<div class="page">
      <h1>Work</h1>
      <p class="lede">What is being built, in order: the lowest number goes first. A person makes an item ready and says when it is done. An item is blocked while a decision it needs is still open.</p>
      ${sections || '<p class="empty">There is no work yet.</p>'}
    </div>`;
  }

  function viewWorkItem(id) {
    const w = workItem(id);
    if (!w) return `<div class="page"><p class="empty">There is no work item ${esc(id)}. <a href="#/work">All work</a></p></div>`;
    const waiting = (w.needs || []).filter((n) => n.waiting);
    const blocked = w.blocked ? `<div class="banner"><p><b>Blocked.</b> It waits for ${waiting.map((n) => { const d = decision(n.id); return `${decisionLink(n.id)} (${esc(n.effective)}${d && d.status === 'open' ? `, for ${esc(d.decider)}` : ''})`; }).join(' and ')}.</p></div>` : '';
    const facts = [];
    if ((w.needs || []).length) facts.push(['Needs', needsLine(w)]);
    if ((w.covers || []).length) facts.push(['Touches', `<span class="chips">${w.covers.map((r) => refLink(r, elementLabel(r))).join('')}</span>`]);
    if ((w.context || []).length) facts.push(['Background', w.context.map((c) => fileLink(c.split('#')[0])).join('<br>')]);
    if (w.readyBy) facts.push(['Made ready', `${fmtDate(w.readyOn)} by ${esc(w.readyBy)}`]);
    facts.push(['File', fileLink(w.file)]);
    return `<div class="page narrow">
      <a class="crumb" href="#/work">All work</a>
      <div class="dhead"><span class="no">${w.id}</span><span>${esc(workWord[w.status] || w.status)}</span>${workTags(w)}</div>
      <h1>${esc(w.title)}</h1>
      ${blocked}
      <h2>Goal</h2><div class="prose">${w.goal}</div>
      <h2>Done when</h2><div class="prose">${w.doneWhen}</div>
      <h2>Out of scope</h2><div class="prose">${w.outOfScope}</div>
      ${w.log ? `<h2>Log</h2><div class="prose">${w.log}</div>` : ''}
      <h2>For the record</h2>
      <dl class="facts">${facts.map(([k, v]) => `<dt>${k}</dt><dd>${v}</dd>`).join('')}</dl>
    </div>`;
  }

  // ---------- problems ----------

  function viewProblems() {
    const list = D.findings;
    return `<div class="page narrow">
      <h1>${list.length ? plural(list.length, 'thing', 'things') + ' to put right' : 'Nothing to put right'}</h1>
      <p class="lede">What <code>accord check</code> reports for this copy of the repository. This is for the people who maintain it.</p>
      <ul class="findings">${list.map((f) => `<li>
        <div class="where">${esc(f.file || f.subject || '')}${f.line ? ':' + f.line : ''} <span class="tag ${f.severity === 'error' ? 'look' : 'quiet'}">${esc(f.rule)}</span></div>
        <p class="msg">${esc(f.message)}</p>${f.fix ? `<p class="fix">${esc(f.fix)}</p>` : ''}</li>`).join('')}</ul>
    </div>`;
  }

  // ---------- render ----------

  function render() {
    const r = route();
    if (r.name === 'ref') { followRef(r.arg); return; }
    let body;
    switch (r.name) {
      case 'overview': body = viewOverview(); break;
      case 'model': body = viewModel(); break;
      case 'processes': body = viewProcess(r.arg); break;
      case 'api': body = viewAPI(); break;
      case 'decisions': body = r.arg ? viewDecision(r.arg) : viewDecisions(); break;
      case 'adrs': body = r.arg ? viewADR(r.arg) : viewADRs(); break;
      case 'guide': body = viewGuide(r.arg); break;
      case 'work': body = r.arg ? viewWorkItem(r.arg) : viewWork(); break;
      case 'problems': body = viewProblems(); break;
      default: body = viewOverview();
    }
    const scroller = app.querySelector('.api > .scroll');
    const keep = scroller ? scroller.scrollTop : null;
    const inspectorTop = (app.querySelector('.inspector') || {}).scrollTop;
    app.innerHTML = shell(r, body);
    document.title = `${D.project.name}: accord`;
    // A bare [[reference]] in a text reads as the name of the thing, not as its address.
    app.querySelectorAll('.prose a.ref[data-ref]').forEach((a) => {
      const ref = a.dataset.ref;
      const el = D.elements[ref];
      if (!el) { a.removeAttribute('href'); a.title = 'This is not in the system (any more).'; return; }
      if (a.textContent.trim() === ref) {
        a.textContent = el.kind === 'decision' ? `decision ${el.label}` : el.kind === 'doc' || el.kind === 'adr' ? el.label : `${(kindWord[el.kind] || '').toLowerCase()} ${el.label}`;
      }
      a.dataset.label = '1';
      a.title = ref;
    });
    app.querySelectorAll('svg.canvas').forEach(setupCanvas);
    if (keep !== null && app.querySelector('.api > .scroll') && r.name === lastRoute) app.querySelector('.api > .scroll').scrollTop = keep;
    if (inspectorTop && app.querySelector('.inspector') && state.selected === lastSelected) app.querySelector('.inspector').scrollTop = inspectorTop;
    if (r.name !== lastRoute || r.arg !== lastArg) {
      if (!['model', 'processes', 'api'].includes(r.name)) window.scrollTo(0, 0);
    }
    lastRoute = r.name; lastArg = r.arg; lastSelected = state.selected;
  }
  let lastRoute = '', lastArg = '', lastSelected = null;

  // ---------- pan and zoom ----------

  function setupCanvas(svg) {
    const key = svg.dataset.canvas;
    const w = +svg.dataset.w, h = +svg.dataset.h;
    const vp = svg.querySelector('.viewport');
    const box = svg.getBoundingClientRect();
    const head = svg.parentNode.querySelector('.board-head');
    const fit = () => {
      // Leave the title and the legend clear of the drawing.
      const top = (head ? head.getBoundingClientRect().height : 60) + 30, pad = 28;
      const k = Math.min((box.width - pad * 2) / w, (box.height - top - pad - 30) / h, 1.15);
      return { k, x: (box.width - w * k) / 2, y: top + Math.max(0, (box.height - top - 30 - h * k) / 2) };
    };
    let v = state.views[key] || (state.views[key] = fit());
    const apply = () => vp.setAttribute('transform', `translate(${v.x},${v.y}) scale(${v.k})`);
    apply();
    svg._fit = () => { v = state.views[key] = fit(); apply(); };
    svg._zoom = (factor, cx = box.width / 2, cy = box.height / 2) => {
      const k = Math.min(3, Math.max(0.2, v.k * factor));
      v.x = cx - (cx - v.x) * (k / v.k);
      v.y = cy - (cy - v.y) * (k / v.k);
      v.k = k;
      apply();
    };
    svg.addEventListener('wheel', (ev) => {
      ev.preventDefault();
      const r = svg.getBoundingClientRect();
      if (ev.ctrlKey || ev.metaKey) svg._zoom(Math.exp(-ev.deltaY * 0.01), ev.clientX - r.left, ev.clientY - r.top);
      else { v.x -= ev.deltaX; v.y -= ev.deltaY; apply(); }
    }, { passive: false });
    let drag = null;
    svg.addEventListener('pointerdown', (ev) => {
      if (ev.button !== 0) return;
      drag = { x: ev.clientX, y: ev.clientY, vx: v.x, vy: v.y, moved: false };
    });
    svg.addEventListener('pointermove', (ev) => {
      if (!drag) return;
      const dx = ev.clientX - drag.x, dy = ev.clientY - drag.y;
      if (!drag.moved && Math.hypot(dx, dy) < 4) return;
      if (!drag.moved) { drag.moved = true; svg.setPointerCapture(ev.pointerId); svg.classList.add('panning'); }
      v.x = drag.vx + dx; v.y = drag.vy + dy; apply();
    });
    const end = (ev) => {
      if (drag && drag.moved) { svg._dragged = true; setTimeout(() => { svg._dragged = false; }, 0); }
      drag = null; svg.classList.remove('panning');
      if (ev && svg.hasPointerCapture && svg.hasPointerCapture(ev.pointerId)) svg.releasePointerCapture(ev.pointerId);
    };
    svg.addEventListener('pointerup', end);
    svg.addEventListener('pointercancel', end);
  }

  // ---------- events ----------

  function activate(target, ev) {
    const svg = target.closest('svg.canvas');
    if (svg && svg._dragged) return;
    const goEl = target.closest('[data-go]');
    if (goEl) { go(goEl.dataset.go); return; }
    const act = target.closest('[data-act]');
    if (act) {
      switch (act.dataset.act) {
        case 'theme': {
          const now = document.documentElement.dataset.theme || (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
          const next = now === 'dark' ? 'light' : 'dark';
          document.documentElement.dataset.theme = next;
          try { localStorage.setItem('accord-theme', next); } catch (e) { /* private mode */ }
          break;
        }
        case 'filter': state.filter = act.dataset.filter; break;
        case 'deselect': state.selected = null; break;
        case 'unpreview': state.preview = null; break;
        case 'preview': {
          const d = decision(act.dataset.decision);
          const o = d.options.find((x) => x.id === act.dataset.option);
          state.preview = { decision: d.id, option: o.id };
          state.layers.drafted = true;
          const first = (o.changes || [])[0];
          if (first) { followRef(first.ref); return; }
          break;
        }
        case 'zoom': {
          const c = app.querySelector('svg.canvas');
          if (c) { const dir = +act.dataset.dir; if (dir === 0) c._fit(); else c._zoom(dir > 0 ? 1.25 : 0.8); }
          return;
        }
      }
      render();
      return;
    }
    const sel = target.closest('[data-select]');
    if (sel) { state.selected = sel.dataset.select; render(); return; }
    const refEl = target.closest('svg.canvas [data-ref]');
    if (refEl) { state.selected = refEl.dataset.ref; render(); if (ev) ev.stopPropagation(); return; }
    if (svg && state.selected) { state.selected = null; render(); }
  }

  app.addEventListener('click', (ev) => {
    if (ev.target.closest('a[href]') && !ev.target.closest('[data-act]')) return;
    activate(ev.target, ev);
  });
  app.addEventListener('keydown', (ev) => {
    if ((ev.key === 'Enter' || ev.key === ' ') && ev.target.matches('svg [tabindex]')) { ev.preventDefault(); activate(ev.target, ev); }
    if (ev.key === 'Escape' && state.selected) { state.selected = null; render(); }
  });
  app.addEventListener('change', (ev) => {
    const layer = ev.target.dataset.layer;
    if (layer) { state.layers[layer] = ev.target.checked; render(); return; }
    const form = ev.target.closest('form[data-form="decide"]');
    if (form) {
      const f = state.deciding[form.dataset.decision];
      const data = new FormData(form);
      f.option = data.get('option') || ''; f.sure = !!data.get('sure');
      if (data.get('by')) f.by = data.get('by');
    }
  });
  app.addEventListener('input', (ev) => {
    const form = ev.target.closest('form[data-form="decide"]');
    if (form && ev.target.name === 'note') state.deciding[form.dataset.decision].note = ev.target.value;
  });
  app.addEventListener('submit', (ev) => {
    const form = ev.target.closest('form[data-form="decide"]');
    if (form) { ev.preventDefault(); submitDecision(form); }
  });
  window.addEventListener('hashchange', () => {
    const r = route();
    if (r.name !== 'ref' && !['model', 'processes', 'api'].includes(r.name)) state.selected = null;
    render();
  });
  let resizeTimer;
  window.addEventListener('resize', () => { clearTimeout(resizeTimer); resizeTimer = setTimeout(() => { state.views = {}; render(); }, 150); });

  // ---------- live data, under `accord serve` ----------

  async function reload() {
    const res = await fetch('data.json', { cache: 'no-store' });
    if (!res.ok) return;
    D = await res.json();
    if (state.selected && !D.elements[state.selected]) state.selected = null;
    if (state.preview && !decision(state.preview.decision)) state.preview = null;
    state.views = {};
    render();
  }

  if (D.mode === 'local' && 'EventSource' in window) {
    const source = new EventSource('events');
    source.addEventListener('change', () => { reload().catch(() => {}); });
  }

  try {
    const saved = localStorage.getItem('accord-theme');
    if (saved) document.documentElement.dataset.theme = saved;
  } catch (e) { /* private mode */ }

  render();
})();
