// CloudFront Function (cloudfront-js-2.0), viewer-request, on the
// nexus.pratyushes.dev distribution. Takes over the redirect rules that
// Cloudflare ran before the site moved to CloudFront (see docs/reliability.md):
//   /download              -> latest Windows installer
//   /install, /install.ps1 -> latest Windows install script (irm ... | iex)
var GH = 'https://github.com/Mpratyush54/nexus/releases/latest/download/';
var TARGETS = {
  '/download': GH + 'Nexus-Setup.exe',
  '/install': GH + 'install-windows.ps1',
  '/install.ps1': GH + 'install-windows.ps1'
};

function handler(event) {
  var request = event.request;
  var target = TARGETS[request.uri];
  if (target) {
    return {
      statusCode: 302,
      statusDescription: 'Found',
      headers: {
        location: { value: target },
        'cache-control': { value: 'no-store' }
      }
    };
  }
  return request;
}
