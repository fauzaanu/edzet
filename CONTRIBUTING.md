# Contributing to Edzet

Thanks for wanting to help. Edzet is alpha software, and the priority right now is making the core product stable.

## What we accept

Pull requests are welcome for:

- Bug fixes, including crashes, data loss and security problems
- Performance and reliability improvements that do not change behaviour
- Fixes to multilingual and RTL/LTR typing (including Dhivehi/Thaana), direction, fonts, wording, and mixed-script text
- Tests and documentation
- Build and packaging fixes

**We are not accepting new features until the core is stable.** A pull request that adds one will be closed, however good it is. You can still:

- Open an issue to describe the idea, so it is on record for later
- Build it as a plugin, which needs no change to Edzet (see [docs/PLUGINS.md](docs/PLUGINS.md))

If you are not sure whether something is a fix or a feature, open an issue and ask first.

## Reporting a bug

Include your operating system and version, the steps to reproduce it, what you expected and what happened. For AI problems, name the provider and model. Remove API keys, tokens and private writing from anything you paste.

## Sending a pull request

1. Keep it to one fix, and say which issue it solves.
2. Add a test that fails without your change, where that is practical.
3. Follow the project rules in [AGENTS.md](AGENTS.md).
4. Review and accept the [Contributor License Agreement (CLA)](CLA.md) by checking the CLA box in the pull request template (required before any external PR can be merged).
5. Run `make hooks` once. It adds a quick pre-push check for AI credit lines. GitHub Actions runs the CI jobs on your pull request.
6. Do not add AI credit lines (such as `Co-Authored-By`) to commits. The hook rejects them. You are responsible for everything you submit, however you wrote it.

CI runs lint, frontend checks and Linux amd64 Go tests on qualifying pull requests. Platform-specific paths add corresponding Go tests. All platforms run nightly. Mention any native builds or installer tests you ran in your pull request.

## Trademarks

The AGPL-3.0 code license does not grant rights to the **Edzet** name, logo, or `edzet.com` branding. If you distribute modified builds or forks, see [TRADEMARK.md](TRADEMARK.md).
