# Husky

Husky 是自架 GitLab 的微服務部署控制台。開發者在服務看板安排工單，測試人員查各環境實際部署的版本，發版負責人從 UAT 核准的候選追溯到正式產物。跨服務共用主單號，各 repo 獨立發版。

- **使用**　[接入 GitLab、移卡與發版](docs/guides/user-guide.md)
- **安裝**　[Docker Compose、LDAP、備份與升級](deploy/README.md)
- **理解產品**　[產品規格與驗收](docs/requirements/spec.md) · [介面設計](DESIGN.md) · [互動原型](lab/ui-options/index.html)
- **開發**　[本機啟動與 CI](docs/guides/development.md) · [架構](docs/architecture/overview.md) · [API 契約](docs/api/README.md) · [協作規範](AGENTS.md)

工作區外掛與服務高可用預設關閉。啟用前請確認實機驗收進度，見[外掛交接](docs/tracking/handoff/PL-integration.md)與[高可用交接](docs/tracking/handoff/HA-integration.md)。
