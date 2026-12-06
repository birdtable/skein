# Security

## Reporting a vulnerability

Please report a vulnerability privately, through GitHub's private vulnerability reporting:
the **Report a vulnerability** button on this repository's
[Security tab](https://github.com/birdtable/skein/security/advisories/new). Please don't open
a public issue, pull request or discussion for it.

Say what you found, how to reproduce it, and what it lets someone do. We reply to say we
have it, and keep you told as we fix it. Once a fixed release is out, we publish an advisory
and credit you, unless you'd rather not be named.

## Supported versions

Only the latest minor release gets security fixes. skein is below 1.0, so a fix ships as
the next patch or minor release.

## What skein guards

skein starts and stops agents and holds no credentials of its own: it uses the git, gh and
Claude Code logins already on the machine. Reports we especially want:

- a way to make skein run a command its files or a roster did not name;
- a way for another account on the machine to change what skein reads or runs;
- a way for a web page to read `skein view`, which listens on loopback only;
- a way past the guards skein's Claude Code plugin installs, such as the push gate;
- a way to make the ssh launcher reach a host machine.toml did not name, or run there a
  command the roster did not name.

## The ssh launcher: what you trust

skein never listens on a network and holds no credential. The ssh launcher is the one place
it reaches another machine itself, and only where the machine's owner opts in. It is never a default, and a roster, a kind's
file or an agent's file can't choose it. Only machine.toml's `[launcher]` table does, with
`kind = "ssh"` and the one `host` it reaches.

With it, skein runs the system `ssh` by its argv, never through a shell, in batch mode
(`BatchMode=yes`), so it never stops to ask for a password, a passphrase or a new host key.
It runs as the person running skein, to the host machine.toml names, with that person's own
keys, ssh agent and `known_hosts`. skein adds no key, writes no `known_hosts` line and
accepts no host key for you. Whoever can run ssh as you to that host can do what skein does
there, and that is the trust you extend to it.

What is built today: machine.toml's `[launcher]` is read and checked, and a roster that
names the ssh launcher is refused, saying it belongs in machine.toml (#4422). No start runs
over ssh.
