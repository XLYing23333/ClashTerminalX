// Copy to ~/.clashtx/config/global_script.js. No Node.js is required.
function main(config) {
  const rules = config.rules || [];
  const additions = ["DOMAIN-SUFFIX,example.com,DIRECT", "IP-CIDR,203.0.113.10/32,DIRECT,no-resolve"];
  config.rules = additions.filter(rule => !rules.includes(rule)).concat(rules);
  config.dns = config.dns || {};
  config.dns["fake-ip-filter"] = [...new Set([...(config.dns["fake-ip-filter"] || []), "example.com", "*.example.com", "203.0.113.10"])];
  return config;
}
