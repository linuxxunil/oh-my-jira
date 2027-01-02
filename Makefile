.PHONY: hooks test e2e build-amd64 build-arm64
hooks: ## 啟用提交前檢查
	git config core.hooksPath .githooks
test:
	go vet ./... && go test ./...
	cd web && npm run check && npm test
	python3 -m unittest discover -s scripts/hq-probe
	python3 -m unittest discover -s scripts/precommit
e2e:
	scripts/e2e.sh
build-amd64:
	docker buildx build --platform linux/amd64 --load -t oh-my-jira:latest .
build-arm64:
	docker buildx build --platform linux/arm64 --load -t oh-my-jira:latest-arm64 .
