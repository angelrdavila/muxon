---
name: design-file
description: Write or update DESIGN.md, the file that says how this project looks
---

# Write or update the design file

The design file says how the project looks today, so that a new screen fits in.
Its reader has never seen the project.

## Which file

- Use the file that the goal names.
- If the goal names none, use `file` under `[design]` in `muxon.toml`.
- If that is not set, use `DESIGN.md` in the root of the project.
- Change no other file for this.

## 1. Find where the look is defined

- List the root. Read the README and the build files to learn what the project is and what it is built with.
- Find the code that draws what the user sees, in any form: pages, windows, scenes, terminal output, print.
- Read two or three of these places in full.
- Follow the names of their colors, fonts and sizes to where the values are set. Read those files too.
- Nothing found? Search for a text that the user sees, and start from the file that has it.

## 2. No interface yet?

- Don't guess a look.
- Ask with `ask_user`, one question at a time, at most three: who uses it and on what, how it should feel, which colors or examples to follow.
- Write down only the answers, each marked "from the user".
- No answer? List the questions under Open.

## 3. Write the file

Use these headings. Leave one out if this kind of interface has no such thing.

- **Overview**: what it is, who uses it, on what it runs, and the impression it makes. Three sentences.
- **Colors**: a table with name, exact value, what it is for, and file. Include light and dark if both exist.
- **Type**: fonts, sizes, weights, and where each is used.
- **Spacing and layout**: the steps in use, widths, and how a screen is divided.
- **Shapes**: corners, borders, shadows, lines, icons.
- **Components**: the common ones, how each looks, and its states, such as focused, disabled, empty and failed.
- **Words**: the tone, with two or three real texts from the interface.
- **Avoid**: what would look wrong here, judged by what the project does.
- **Open**: what you looked for and did not find.

## Rules

- Every value comes from the project. Copy it as it is written there.
- Name the file where you found it.
- Never invent, round or convert a value.
- Never fill a gap with what is usual elsewhere. Put it under Open.
- If two places disagree, name both. Say which one is used more.
- At most two pages, about 120 lines. Leave out what is used only once.

## If the file exists

- Read all of it first.
- Keep what the user wrote, in their words and order.
- Correct a value only if the project now has another one.
- Add what is missing. If the project does something else than a rule of the user, keep the rule and name the difference under Open.

## Last

- Search the project for five values of your file. Correct each one that is not there.
- Call `preview` with the path of the file. That shows it to the user.
- Is there more to do in this goal? Do that now. Else say in two sentences what the file covers and what is open.
