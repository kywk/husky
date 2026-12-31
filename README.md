![A husky in front of a ticket board, with build, test and deploy steps below](docs/assets/brand/hero.png)

# Husky

English | [繁體中文](README.zh-TW.md)

Husky is a self-hosted deployment and release console for microservices on a self-managed GitLab. It shows which tickets are really in each environment, and takes a version accepted in UAT to production.

[Try the online demo](https://kywk.github.io/husky/demo/?lang=en). It uses synthetic data and needs no account.

## Why Husky

When one ticket spans several repos, it’s hard to tell from branches and pipelines what DEV, SIT and UAT are running right now, or whether production got exactly what was accepted.

Husky is for teams that develop one branch per ticket, share test environments and release each service on its own schedule.

## How it works

```mermaid
flowchart LR
  A[Push a ticket branch] --> B[Plan on the service board]
  B --> C[Build in card order]
  C --> D[GitLab CI deploys]
  D --> E[Husky checks the evidence]
  E --> F[Approve in UAT]
  F --> G[Release and archive]
```

- **Plan with cards.** Dragging a card says what should be deployed. The version in the environment changes only after a deployment is verified.
- **Find conflicts early.** Husky merges the tickets in order on a separate branch and stops at the first conflict, before anything is deployed.
- **See every service.** One page shows where a ticket is in each service.
- **Release what was accepted.** Production gets the approved commit and artifact. Two-person approval, release freezes and rollback are available.

GitLab CI still builds and deploys your services. Husky decides what to build, triggers it and checks the result.

## Quick start

To run the demo on your computer, you need Git and Node.js 22.22 or later:

```bash
git clone https://github.com/kywk/husky.git
cd husky/web
npm ci
npm run dev:demo
```

Add `?lang=en` to the address in the terminal, open it and choose “Developer”. The environment overview lists sample services and the tickets in each environment. Nothing is deployed, and reloading the page resets your changes.

To use Husky with your GitLab, you need Docker Compose, PostgreSQL and a company LDAP or AD. Follow the [deployment guide](deploy/README.md).

## Documentation

- [User guide](docs/en/guides/user-guide.md): connect GitLab, move cards, release and troubleshoot
- [Deployment guide](deploy/README.md): install, configure, back up and upgrade
- [Architecture](docs/en/architecture/overview.md) and [API](docs/api/README.md)
- [Development guide](docs/en/guides/development.md): run it from source and test it
- [All documentation](docs/README.md)

## Status

Husky is at an early stage. Interfaces and the data model can still change. Some acceptance on real infrastructure is not finished, so check the [release readiness list](docs/tracking/deploy-readiness.md) (Traditional Chinese) before production use. Workspace plugins and high availability are optional and off by default.

## Contributing

Report problems and ideas in [GitHub Issues](https://github.com/kywk/husky/issues). Before you change code, read the [development guide](docs/en/guides/development.md) and the [collaboration rules](AGENTS.md) (Traditional Chinese).

## License

[Apache License 2.0](LICENSE). See also [NOTICE](NOTICE).
