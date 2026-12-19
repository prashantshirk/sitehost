.PHONY: dev test build
dev:
	./scripts/dev.sh
test:
	./scripts/test.sh
build:
	go build -o .bin/sitehost-api ./apps/api
	go build -o .bin/sitehost-publisher ./services/publisher
	cd apps/web && npm install && npm run build
