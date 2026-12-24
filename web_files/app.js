(() => {
  const $ = (id) => document.getElementById(id);
  const st = { token: null, script: null, seq: 0, validUntil: 0, cursor: null, params: null, busy: null };

  async function raw(method, path, { body, signed } = {}) {
    const headers = {};
    const tk = new URLSearchParams(location.search).get('t') || sessionStorage.getItem('tk');
    if (tk) { sessionStorage.setItem('tk', tk); headers['x-tester'] = tk; }
    if (st.token) headers['x-session'] = st.token;
    if (signed && st.script) {
      const ts = String(Date.now()), seq = String(++st.seq);
      headers['x-ts'] = ts; headers['x-seq'] = seq; if (st.script.edge) headers['x-edge-key'] = st.script.edge;
      headers['x-sig'] = st.script.sign(method, path, ts, seq, st.token);
    }
    if (body) headers['content-type'] = 'application/json';
    return fetch(path, { method, headers, body: body ? JSON.stringify(body) : undefined });
  }

  async function ensure() {
    if (st.busy) return st.busy;
    if (st.token && st.script && Date.now() < st.validUntil - 20000) return;
    st.busy = (async () => {
      if (!st.token) {
        const r = await raw('POST', '/api/v1/session');
        st.token = (await r.json()).token; st.script = null;
      }
      const boot = await raw('GET', '/api/v1/boot');
      if (boot.status === 401) { st.token = null; st.busy = null; return ensure(); }
      if (!boot.ok) { st.busy = null; throw new Error(boot.status === 429 ? 'Rate limited — try again in a minute' : 'Blocked (' + boot.status + ')'); }
      st.script = (0, eval)(await boot.text());
      const ch = await (await raw('GET', '/api/v1/challenge')).json();
      const pow = st.script.pow(ch.nonce, ch.bits);
      const device = st.script.device();
      const proof = st.script.proof(ch.nonce, pow, device);
      const v = await (await raw('POST', '/api/v1/validate', { body: { nonce: ch.nonce, pow, proof, device }, signed: true })).json();
      st.validUntil = Date.now() + v.ttlMs;
    })();
    try { await st.busy; } finally { st.busy = null; }
  }

  async function call(method, path, body) {
    await ensure();
    let r = await raw(method, path, { body, signed: true });
    if (r.status === 401) { st.token = null; await ensure(); r = await raw(method, path, { body, signed: true }); }
    if (r.status === 429) throw new Error('slow down');
    if ((r.headers.get('content-type') || '').includes('protobuf')) return st.script.decode(new Uint8Array(await r.arrayBuffer()), path.includes('typeahead') ? 'TA' : 'Resp');
    return r.json();
  }

  const esc = (s) => String(s).replace(/[&<>]/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;' })[c]);
  function render(items, append) {
    const html = items.map((p) => `<div class="post"><div><span class="who">@${esc(p.author.handle)}</span> <span class="muted">${new Date(p.created_at * 1000).toLocaleDateString()}${p.place ? ' · ' + esc(p.place.name) : ''}</span></div>
      <div>${esc(p.text).replace(/#(\w+)/g, '<span class="tag">#$1</span>')}</div>
      <div class="meta"><span>♥ ${p.likes}</span><span>↩ ${p.replies}</span>${p.reposts !== undefined ? `<span>⟲ ${p.reposts}</span>` : ''}</div></div>`).join('');
    if (append) $('list').insertAdjacentHTML('beforeend', html); else $('list').innerHTML = html;
  }

  async function search(params, append) {
    st.params = params;
    $('status').textContent = 'Searching…';
    try {
      const d = await call('POST', '/api/v1/search/posts', { ...params, cursor: append ? st.cursor : undefined });
      st.cursor = d.next_cursor;
      render(d.items, append);
      $('more').style.display = d.next_cursor ? '' : 'none';
      $('status').textContent = d.total !== undefined ? `${d.total} posts` : `${$('list').children.length} posts shown`;
    } catch (e) { $('status').textContent = e.message; }
  }

  let timer;
  $('q').addEventListener('input', () => {
    clearTimeout(timer);
    const q = $('q').value.trim().replace(/^#/, '');
    if (!q) { $('sugg').style.display = 'none'; return; }
    timer = setTimeout(async () => {
      try {
        const { items } = await call('GET', '/api/v1/typeahead?q=' + encodeURIComponent(q));
        $('sugg').innerHTML = items.map((i, n) => `<div data-n="${n}"><span>${esc(i.label)}</span><span class="muted">${i.type}${i.count !== undefined ? ' · ' + i.count : ''}</span></div>`).join('');
        $('sugg').style.display = items.length ? 'block' : 'none';
        $('sugg').onclick = (e) => {
          const el = e.target.closest('[data-n]'); if (!el) return;
          const it = items[+el.dataset.n]; $('sugg').style.display = 'none';
          if (it.type === 'place') search({ place_id: it.id }); else if (it.type === 'hashtag') search({ hashtag_id: it.id }); else search({ q: it.label.replace('@', '') });
        };
      } catch {}
    }, 220);
  });
  $('q').addEventListener('keydown', (e) => { if (e.key === 'Enter') { $('sugg').style.display = 'none'; search({ q: $('q').value.trim() }); } });
  $('more').onclick = () => search(st.params, true);
})();
