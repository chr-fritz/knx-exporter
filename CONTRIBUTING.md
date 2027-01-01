# Contributing

Contributions are welcome from people who use knx-exporter.

## Issues

Report bugs and requests in the [issues](https://github.com/chr-fritz/knx-exporter/issues). Say how you use
the exporter and, for a bug, which version and which KNX device or gateway is involved. Bugs in the KNX
library itself belong into [knx-go](https://github.com/chr-fritz/knx-go/issues).

Automated issues from people who do not use the exporter are closed, even if the finding is correct.

## Pull requests

- Say in the description how you use knx-exporter and how the change helps you.
- Ask in the issue before you start to work on it. It may already be in progress.
- Run `make ci-check` before you commit.
- Follow the commit conventions in [AGENTS.md](AGENTS.md). They apply to people and to AI agents.

The [README](README.md#contributing) describes the steps from the fork to the pull request.

Automated pull requests from people who do not use the exporter are closed, even if the change is
correct. Every pull request costs review time, and a change needs somebody who can answer questions
about it.

## AI agents

You may use AI agents, but you MUST say so. Add a `Co-Authored-By` trailer with the agent and its model
to every commit it wrote or helped to write, and name the agent at the end of the description of every
pull request and every issue it found, wrote or helped to write.

You are responsible for what you submit: read it, understand it and answer questions yourself.

Pull requests without this attribution are not merged, and issues without it are closed.
