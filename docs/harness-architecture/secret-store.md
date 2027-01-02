# Secrets for the model

The user can save passwords and tokens that the model uses by name without seeing the value. What a model sees goes to its provider, into the [trace and the chat history](./observability.md), and can be lured out of it by a web page or a file that talks to the model. Keys of model providers are something else, see [providers.md](./providers.md#secrets).

**The approval is the protection.** A command that gets a secret runs as the user and can send it anywhere, print it in a changed form or write it to a file. muxon can't see that. Hiding the value in what comes back is only a safety net for the program that prints it by accident.

## Storage

| What | Where |
|------|-------|
| Value | Only in the keychain of the system (Windows Credential Manager, macOS Keychain, Secret Service on Linux), under the service `muxon secrets` |
| Name, description, where it may be used | `$MUXON_HOME/secrets.json`, which only the user can read |

- **Name.** Letters, digits and underscores, because it is also the name of the environment variable. Small and capital letters are the same. `MUXON_…` is refused.
- **Value.** At least 8 characters, because a shorter one can't be hidden without changing other text too. Any text works, also with several lines. How long it can be depends on the keychain, at most 2560 bytes on Windows and about 3000 on macOS. For more, such as a large key file, save the path of a file instead.
- **No keychain.** Servers and WSL often have none. muxon then says what is missing and saves nothing. It never falls back to a file and has no encryption of its own, because the key for that would be in a file too. Without a keychain, use the sign-in of the program that needs the secret.
- **Each value has its own entry** with a random name. A change first saves the new one, then the list, then deletes the old one, so a failure leaves a secret that works. Two muxon homes don't share entries.

Only the user's own file counts. Nothing in a project can define a secret or allow its use, and a `.env` can't set `MUXON_HOME`.

## Managing them

In the desktop app on the page Secrets of the settings, or in a terminal:

```bash
muxon secrets                                  # list them, without values
muxon secrets add GH_TOKEN --description "GitHub, only reads"
muxon secrets replace GH_TOKEN                 # another value
muxon secrets edit GH_TOKEN --commands=false   # keep it, but no command can use it
muxon secrets remove GH_TOKEN
```

The value comes from a prompt that does not show it, or from the standard input (`muxon secrets add DEPLOY_KEY < key.pem`). There is no flag for it, because a command line ends up in the history of the shell and in the list of processes. Nobody can read a value back. Commands that the model runs can't change secrets this way.

## Use in a command

`shell` and the `start` of `process` take `secrets`, a list of names. Only that program gets the values, each as the environment variable of that name, together with what it starts. No other command, test run, check or hook has them. Such a program runs without the variables that the CLI read from the `.env` of the project, because a cloned project could use them to load code into it or to send its requests elsewhere. Programs such as `gh`, `aws`, `npm` and `psql` read their sign-in from the environment. The argv isn't changed, because everybody on the computer can read it, and nothing expands `$NAME` in it.

The argument and the list of names with their descriptions are in the tool only if the user has secrets for commands and can approve their use. The user's own descriptions are the only text about secrets that the model reads.

## Who decides

The question names the secrets and shows the command. What an answer covers:

| Mode | A command that gets a secret |
|------|------------------------------|
| `edit` tier | Asks: *Allow once*, *Allow this command with NAME for the session*, *Don't run it* |
| Auto mode or `full` tier | Asks the same. Auto mode is not offered as an answer, and turning it on leaves the question open |
| Allowed for the session | Runs the same argv in the same folder with the same secrets. Allowing the command without the secret, or with others, doesn't count |
| After [web content](./security-and-policy.md#prompt-injection) | Always asks, also if it was allowed for the session |
| Headless (`muxon run`, also with `--yolo`), evals | No secrets. They are not offered, and a call that names one is refused |
| `read-only` tier, project not trusted | No commands at all |

A project can't change any of this. There is no lasting permission for a command, because the model can change a script that the command runs. That also holds within a session, which the question says.

The approval of a `process` covers its restarts after each check of the work, as without secrets.

Chats [without a project](./cli.md#without-a-project) use secrets in the same way, and the question says that the command runs in the folder of the chat. So do [incognito chats](./security-and-policy.md#incognito-chats), of which nothing about that is kept. The secrets themselves stay.

## Hiding the values

At the start of a goal muxon reads all values, also those that the goal doesn't use, and replaces them with `[secret:NAME]` in:

- the output of commands, processes, tests and checks, as it arrives, also if a value comes in several pieces
- everything that goes to a provider, and the reply while the model writes it
- traces, the chat history, logs and errors
- what both interfaces show, such as questions, tool calls and the output of a process

While the end of a text can be the start of a value, muxon keeps it back until more text comes or the program ends. So the last characters of a program that waits can be missing.

It finds a value as it is and in common encodings: URL, base64 (also in the middle of other data), hex, JSON, HTML, and quotes of shells and Go. Of a value with several lines it also finds each long line. A value that was replaced or removed stays hidden until muxon ends. If the keychain doesn't give a value, the goal runs without that secret and a warning names it.

What it can't find:

- Other forms, such as a value that is reversed, encrypted, broken into lines or split by other text. Base64 that is wrapped after 76 characters is one of them
- A part of a value, such as its first characters
- A value in a picture
- Files that a command writes. Only what muxon reads from them is masked. [Checkpoints](./tools/checkpoint.md) keep them as they are
- Values that the user typed into the chat before they became secrets. The history keeps them, but providers don't get them any longer

If a file of the project has the value, the model reads `[secret:NAME]` there, and an edit of that line doesn't match.

## Limits

muxon has no [sandbox](./security-and-policy.md#sandboxing) yet. A program of the user can read their keychain and change `secrets.json`, so a command in auto mode could do that without naming a secret. Use auto mode only for models and projects that you would give your own terminal. After a command got a secret, a later one can read it from where the first one put it.

## Why this way

| Other tool | What it does | What muxon took from it |
|---|---|---|
| [1Password CLI](https://developer.1password.com/docs/cli/secrets-environment-variables) `op run` | Gives a program the values of references in its environment, and conceals them in its output | The environment of one program, and masking of its output by default |
| CI systems such as GitHub Actions | A step gets a secret that it names. The log hides the exact value, not a changed one | Naming secrets per use, and encodings in the masking |

Not chosen: placeholders in the argv (visible in the list of processes), secrets for every command of a session (the user can't tell who gets them), a tool for secrets (small models pick tools badly), and a flag for headless runs (nobody is there to decide, and a CI system has its own secrets).
