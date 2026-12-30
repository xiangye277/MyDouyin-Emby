// Host networking and TMDB adapters enforce all limits outside JavaScript.
(() => {
  const host = __rexHost;
  const values = new Map(), cache = new Map();
  let storedBytes = 0;
  const keyOf = k => String(k);
  const sizeOf = v => JSON.stringify(v === undefined ? null : v).length * 2;
  const put = (map, k, v) => {
    k = keyOf(k);
    const old = map.has(k) ? sizeOf(map.get(k)) + k.length * 2 : 0;
    const next = storedBytes - old + sizeOf(v) + k.length * 2;
    if (k.length > 1024 || (!map.has(k) && map.size >= 256) || next > 262144) throw new Error('storage_limit');
    map.set(k, v); storedBytes = next;
  };
  const del = (map, k) => { k = keyOf(k); if (map.has(k)) { storedBytes -= sizeOf(map.get(k)) + k.length * 2; return map.delete(k); } return false; };
  const request = (url, opts = {}) => host.http({url:String(url || ''), method:opts.method || 'GET', headers:opts.headers || {}, params:opts.params || {}, body:opts.body, decodable:opts.decodable !== false, allow_redirects:opts.allow_redirects});
  const storage = {
    getItem:k => values.has(keyOf(k)) ? values.get(keyOf(k)) : null,
    setItem:(k,v) => put(values,k,String(v)), removeItem:k => del(values,k),
    get:k => values.get(keyOf(k)), set:(k,v) => put(values,k,v), delete:k => del(values,k),
    clear:() => { for (const k of values.keys()) del(values,k); }
  };
  globalThis.Widget = Object.freeze({
    http:Object.freeze({get:(url,opts={}) => request(url,{...opts,method:'GET'}), post:(url,body,opts={}) => request(url,{...opts,body,method:'POST'}), request:(opts={}) => request(opts.url,opts)}),
    tmdb:Object.freeze({get:(path,opts={}) => host.tmdb(String(path || ''),opts.params || {})}),
    html:Object.freeze({load:source => { if (typeof cheerio === 'undefined') throw new Error('html_unavailable_during_metadata_load'); return cheerio.load(String(source || '')); }}),
    storage:Object.freeze(storage),
    sharedCache:Object.freeze({get:async k => cache.get(keyOf(k)),set:async(k,v) => put(cache,k,v),delete:async k => del(cache,k)}),
    alert:async() => ({confirmed:false,cancelled:true}),
    openWebView:async() => { throw new Error('interactive_webview_not_supported'); }
  });
  globalThis.console = Object.freeze({log(){},warn(){},error(){},info(){},debug(){}});
  delete globalThis.__rexHost;
})();
