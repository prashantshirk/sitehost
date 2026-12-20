#!/usr/bin/env bash
# SiteHost full local verification. Never runs GitHub workflows.
set -euo pipefail
cd "$(dirname "$0")/.."
echo "== gofmt check =="
test -z "$(gofmt -l apps services internal)" || { gofmt -l apps services internal; exit 1; }
echo "== go vet =="
go vet ./...
echo "== go test =="
go test ./...
echo "== consistency (docs/env/workflow separation) =="
node scripts/check-consistency.mjs
echo "== builder scripts =="
node builder/scripts/validate-output.mjs examples/plain-site
node builder/scripts/preset-commands.mjs --preset react-vite --package-manager npm --root examples/plain-site >/dev/null
python3 -m py_compile builder/scripts/safe-extract.py
echo "== frontend lint + tests + typecheck + build =="
cd apps/web
[ -d node_modules ] || npm install
npm run lint
npm test
npx tsc --noEmit
npm run build
echo "ALL CHECKS PASSED"
