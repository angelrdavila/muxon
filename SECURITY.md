# Security

## Report a vulnerability

**Don't open a public issue.** Use [the private form](https://github.com/angelrdavila/muxon/security/advisories/new) on GitHub. Only the maintainers can read it.

Say which version you use (`muxon version`), your operating system, what an attacker can do, and the steps to do it. Leave out real keys and private code.

You should get a first answer within a week. We fix it in private, publish a release with an advisory, and name you in it if you like. Please don't make it public before that.

## Supported versions

Only the [newest release](https://github.com/angelrdavila/muxon/releases/latest) gets security fixes.

## What counts

muxon lets a model read and change files and run commands on your computer, within limits. Getting past one of those limits is a vulnerability. For example:

- A project that you don't trust runs code, or loosens your settings.
- The model runs a command or opens a site that needed your approval, without it.
- Web pages or files get past the checks that apply after muxon has read outside content.
- A file tool reads or writes outside of the project, or returns a file on the secret deny list.
- An API key ends up in a log, a trace, or the environment of a command.
- A problem in the release files or in how they are built.

These are not:

- The model does something harmful that you approved, or that auto mode or `--yolo` allows.
- The model follows instructions in a file or page, but stays within the limits. That is a known weakness of models, and the limits are there because of it.
- Attacks by someone who already controls your user account.

[Security and policy](docs/harness-architecture/security-and-policy.md) describes the limits. muxon-server is a separate product, but you can report problems with it in the same way.

## Check a download

Each release has a `checksums.txt`. Releases made since the repository became public also have a signed proof that they were built here:

```bash
gh attestation verify <archive> --repo angelrdavila/muxon
```
