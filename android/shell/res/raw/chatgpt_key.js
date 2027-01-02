(function () {
  'use strict';
  if (window !== window.top || location.origin !== 'https://auth.openai.com' || window.__ombrineKeyInstalled) return;
  window.__ombrineKeyInstalled = true;
  function connect(e) {
    if (e.data !== '__OMBRINE_CHANNEL__' || e.ports.length !== 1) return;
    window.removeEventListener('message', connect);
    install(e.ports[0]);
  }
  window.addEventListener('message', connect);
  function install(port) {
  var pending = {};
  var seq = 0;

  function toU8(b) {
    if (b instanceof ArrayBuffer) return new Uint8Array(b);
    if (ArrayBuffer.isView(b)) return new Uint8Array(b.buffer, b.byteOffset, b.byteLength);
    throw new TypeError('expected BufferSource');
  }
  function b64u(b) {
    var u = toU8(b), s = '';
    for (var i = 0; i < u.length; i++) s += String.fromCharCode(u[i]);
    return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }
  function unb64u(s) {
    s = String(s).replace(/-/g, '+').replace(/_/g, '/');
    while (s.length % 4) s += '=';
    var bin = atob(s), u = new Uint8Array(bin.length);
    for (var i = 0; i < bin.length; i++) u[i] = bin.charCodeAt(i);
    return u.buffer;
  }
  function domErr(name, msg) {
    try { return new DOMException(msg, name); } catch (e) { var x = new Error(msg); x.name = name; return x; }
  }

  function PublicKeyCredential() { throw new TypeError('Illegal constructor'); }
  function AuthenticatorResponse() { throw new TypeError('Illegal constructor'); }
  function AuthenticatorAssertionResponse() { throw new TypeError('Illegal constructor'); }
  AuthenticatorAssertionResponse.prototype = Object.create(AuthenticatorResponse.prototype);
  PublicKeyCredential.isUserVerifyingPlatformAuthenticatorAvailable = function () { return Promise.resolve(false); };
  PublicKeyCredential.isConditionalMediationAvailable = function () { return Promise.resolve(false); };
  PublicKeyCredential.getClientCapabilities = function () {
    return Promise.resolve({ conditionalGet: false, conditionalCreate: false, hybridTransport: false,
      passkeyPlatformAuthenticator: false, userVerifyingPlatformAuthenticator: false });
  };
  PublicKeyCredential.parseRequestOptionsFromJSON = function (j) {
    var o = {};
    for (var k in j) o[k] = j[k];
    o.challenge = unb64u(j.challenge);
    if (j.allowCredentials) o.allowCredentials = j.allowCredentials.map(function (c) {
      return { id: unb64u(c.id), type: c.type || 'public-key', transports: c.transports };
    });
    return o;
  };
  PublicKeyCredential.parseCreationOptionsFromJSON = function (j) {
    var o = {};
    for (var k in j) o[k] = j[k];
    o.challenge = unb64u(j.challenge);
    if (j.user) { o.user = {}; for (var u in j.user) o.user[u] = j.user[u]; o.user.id = unb64u(j.user.id); }
    if (j.excludeCredentials) o.excludeCredentials = j.excludeCredentials.map(function (c) {
      return { id: unb64u(c.id), type: c.type || 'public-key', transports: c.transports };
    });
    return o;
  };

  function makeCredential(p) {
    var resp = Object.create(AuthenticatorAssertionResponse.prototype);
    resp.clientDataJSON = unb64u(p.clientDataJSON);
    resp.authenticatorData = unb64u(p.authenticatorData);
    resp.signature = unb64u(p.signature);
    resp.userHandle = p.userHandle ? unb64u(p.userHandle) : null;
    var cred = Object.create(PublicKeyCredential.prototype);
    cred.id = p.id;
    cred.rawId = unb64u(p.id);
    cred.type = 'public-key';
    cred.authenticatorAttachment = 'cross-platform';
    cred.response = resp;
    cred.getClientExtensionResults = function () { return {}; };
    cred.toJSON = function () {
      return {
        id: p.id, rawId: p.id, type: 'public-key', authenticatorAttachment: 'cross-platform',
        clientExtensionResults: {},
        response: { clientDataJSON: p.clientDataJSON, authenticatorData: p.authenticatorData,
          signature: p.signature, userHandle: p.userHandle || null }
      };
    };
    return cred;
  }

  port.onmessage = function (event) {
    var result = JSON.parse(event.data), id = result.id, ok = result.ok, payload = result.payload;
    var p = pending[id];
    if (!p) return;
    delete pending[id];
    if (ok) p.resolve(makeCredential(payload));
    else p.reject(domErr(payload.name || 'NotAllowedError', payload.message || 'Cancelled'));
  };

  var container = navigator.credentials;
  var origGet = container && container.get ? container.get.bind(container) : null;
  var origStore = container && container.store ? container.store.bind(container) : null;

  function get(options) {
    if (!options || !options.publicKey) {
      return origGet ? origGet(options) : Promise.resolve(null);
    }
    if (options.mediation === 'conditional') {
      return Promise.reject(domErr('NotSupportedError', 'Conditional mediation is not supported'));
    }
    var pk = options.publicKey;
    var req;
    try {
      req = {
        challenge: b64u(pk.challenge),
        rpId: pk.rpId || null,
        timeout: pk.timeout || 0,
        userVerification: pk.userVerification || 'preferred',
        allowCredentials: (pk.allowCredentials || []).map(function (c) {
          return { id: b64u(c.id), type: c.type || 'public-key', transports: c.transports || [] };
        })
      };
    } catch (e) {
      return Promise.reject(domErr('TypeError', String(e)));
    }
    return new Promise(function (resolve, reject) {
      var id = ++seq;
      pending[id] = { resolve: resolve, reject: reject };
      var signal = options.signal;
      if (signal) {
        if (signal.aborted) {
          delete pending[id];
          reject(domErr('AbortError', 'Aborted'));
          return;
        }
        signal.addEventListener('abort', function () {
          if (pending[id]) {
            delete pending[id];
            try { port.postMessage(JSON.stringify({id: id, cancel: true})); } catch (e) {}
            reject(domErr('AbortError', 'Aborted'));
          }
        });
      }
      port.postMessage(JSON.stringify({id: id, request: req}));
    });
  }

  function create(options) {
    return Promise.reject(domErr('NotSupportedError',
      'Ombrine can only sign in with an existing security key, not register a new one.'));
  }

  var replacement = {
    get: get,
    create: create,
    store: function (c) { return origStore ? origStore(c) : Promise.resolve(c); },
    preventSilentAccess: function () { return Promise.resolve(); }
  };
  try {
    Object.defineProperty(navigator, 'credentials', { value: replacement, configurable: true });
  } catch (e) {
    try { container.get = get; container.create = create; } catch (e2) {}
  }
  try {
    Object.defineProperty(window, 'PublicKeyCredential', { value: PublicKeyCredential, configurable: true, writable: true });
    Object.defineProperty(window, 'AuthenticatorResponse', { value: AuthenticatorResponse, configurable: true, writable: true });
    Object.defineProperty(window, 'AuthenticatorAssertionResponse', { value: AuthenticatorAssertionResponse, configurable: true, writable: true });
  } catch (e) {
    window.PublicKeyCredential = PublicKeyCredential;
  }
  }
})();
