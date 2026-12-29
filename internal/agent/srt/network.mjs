import { BlockList } from 'node:net';

// SRT checks resolved addresses at dial time for DNS names. Only ordinary
// DNS names on web ports qualify for the public policy, never IP literals.
function publicWeb({ host, port }) {
  return (port === 80 || port === 443) && host.length <= 253 &&
    /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z](?:[a-z0-9-]{0,61}[a-z0-9])?$/i.test(host) &&
    !/\.(?:localhost|invalid)$/i.test(host);
}

export function initializeWeb(manager, policy, routes) {
  // SRT exempts explicitly granted IP:port pairs from its address guard.
  // Only the pinned callback aliases may use a loopback DNS answer, even
  // when the callback itself runs on a web port.
  const loopback = new BlockList();
  loopback.addSubnet('127.0.0.0', 8);
  loopback.addAddress('::1', 'ipv6');
  const network = policy.network;
  const resolve = network.resolve;
  network.resolve = (host, options, callback) => {
    if (routes.has(host)) return resolve(host, options, callback);
    return resolve(host, options, (err, addresses) => {
      if (err) return callback(err);
      if (addresses.some(({ address, family }) => loopback.check(address, family === 6 ? 'ipv6' : 'ipv4'))) {
        return callback(Object.assign(new Error('Non-public destination'), { code: 'EACCES' }));
      }
      callback(null, addresses);
    });
  };
  return manager.initialize(policy, network.strictAllowlist ? undefined : publicWeb);
}
