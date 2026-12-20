#!/usr/bin/env bash
# Local nginx verification of platform.conf. Needs an nginx binary:
# NGINX_BIN=/path/to/nginx ./deploy/nginx/test-local.sh
set -u
NG="${NGINX_BIN:-nginx}"
ROOT=/tmp/nginx-test/run
rm -rf "$ROOT"; mkdir -p "$ROOT"/{logs,sitehost,usr-share/pages,srv/sites/demo/releases/r1,srv/sites/paused1/releases/r1}
echo '<h1>demo live</h1>' > "$ROOT/srv/sites/demo/releases/r1/index.html"
echo '<h1>tenant 404</h1>' > "$ROOT/srv/sites/demo/releases/r1/404.html"
mkdir -p "$ROOT/srv/sites/demo/releases/r1/assets"; echo 'console.log(1)' > "$ROOT/srv/sites/demo/releases/r1/assets/app.js"
ln -s releases/r1 "$ROOT/srv/sites/demo/current"
echo '<h1>paused</h1>' > "$ROOT/srv/sites/paused1/releases/r1/index.html"
ln -s releases/r1 "$ROOT/srv/sites/paused1/current"; touch "$ROOT/srv/sites/paused1/paused"
echo '<h1>branded 503</h1>' > "$ROOT/usr-share/pages/__sitehost_503.html"
printf 'demo.example.com demo;\npaused1.example.com paused1;\n' > "$ROOT/sitehost/sites.map"
printf 'demo 1;\npaused1 0;\n' > "$ROOT/sitehost/spa.map"
sed -e "s|/etc/nginx/sitehost|$ROOT/sitehost|g" -e "s|/srv/sitehost|$ROOT/srv|g" \
    -e "s|/var/log/nginx|$ROOT/logs|g" -e "s|/usr/share/sitehost/pages|$ROOT/usr-share/pages|g" \
    -e "s|listen 80|listen 127.0.0.1:18099|g" -e '/gzip on;/,/gzip_vary/d' \
    "$(dirname "$0")/platform.conf" > "$ROOT/platform.conf"
cat > "$ROOT/nginx.conf" <<CONF
pid $ROOT/nginx.pid;
error_log $ROOT/logs/error.log warn;
events { worker_connections 64; }
http {
  access_log off;
  client_body_temp_path $ROOT/logs/body;
  proxy_temp_path $ROOT/logs/proxy;
  fastcgi_temp_path $ROOT/logs/fastcgi;
  uwsgi_temp_path $ROOT/logs/uwsgi;
  scgi_temp_path $ROOT/logs/scgi;
  include $ROOT/platform.conf;
}
CONF
chmod -R a+rX "$ROOT"
"$NG" -t -c "$ROOT/nginx.conf" -p "$ROOT" || exit 1
"$NG" -c "$ROOT/nginx.conf" -p "$ROOT"
sleep 1
check() { code=$(curl -s -o /tmp/nginx-test/body -w '%{http_code}' -H "Host: $1" "http://127.0.0.1:18099$2"); echo "$1$2 -> $code $(head -c 60 /tmp/nginx-test/body)"; }
check demo.example.com /
check demo.example.com /some/spa/route
check demo.example.com /assets/missing.js
check demo.example.com /assets/app.js
check demo.example.com /.env
check paused1.example.com /
check unknown.example.com /
check evil.com /
"$NG" -c "$ROOT/nginx.conf" -p "$ROOT" -s stop
