---
name: mockup
description: Make or change a mock-up, a page that shows how a screen would look before the project's code changes
---

# Make or change a mock-up

A mock-up is an HTML page that looks like the real screen. It does not run the project's code.
The user opens it and says what to change.

## Where

- First `list` the folder `.muxon/mockups`. An error means that there is no mock-up yet.
- A new screen: `.muxon/mockups/<short name>/index.html`, with `style.css` beside it.
- A change: edit the files of that mock-up, then go to step 4.
- Another version to compare: a new folder.
- Change nothing outside `.muxon/mockups`, except the design file in step 1.

## 1. Learn the look

- Your instructions name a file that says how the project looks? Read it. Go to step 2.
- There is a mock-up already? Read its `style.css` and keep that look. Go to step 2.
- Else ask once with `ask_user`: "There is no design file yet. Write it first, so that mock-ups fit your app?" Choices: "Yes, write it first" and "No, only the mock-up".
- Yes: load the skill `design-file` and write that file. Don't stop there. Go to step 2.
- No, or no answer: don't ask again. Find where the project sets its colors, fonts, sizes and spacing. Read those files.

## 2. Learn the screen

- Read the code of this screen, or of the one most like it.
- Take its real texts, names and parts.
- Choose the states that matter, such as empty, filled in and failed.
- Not a web page? Draw the window, terminal or device in HTML, with everything in it.

## 3. Write the page

- Use the exact values of the project.
- `write` at most 150 lines at once. Add the rest with `patch`.
- Load nothing from the internet. Draw icons as inline SVG. Copy images into the folder, or draw a box with their name.
- A font may be missing. Name the project's font first, then a common one like it.
- A short script may switch between states.

## 4. Look at it and improve it

- Call `preview` with the path of `index.html`, also after a change.
- That is how a mock-up runs. Don't start a server or the project for it.
- It shows the page to the user. It gives you pictures of it, wide and narrow, and its layout problems.
- You wrote the page, so you will tend to like it. Look for what is wrong, and write down the three worst faults.
- Fix them and call `preview` again. Look at most three times.

## 5. End

- End the goal. Say in two sentences what the page shows and what in it is made up.
- Name what is still weak.
- Ask there what to change. Don't use `ask_user` for that.

## Rules for a good page

- Text stands out from its background, small and gray text too.
- One set of text sizes. One set of spacing steps.
- One main action per screen. The others are quieter.
- What belongs together is close together and lines up.
- What can be clicked looks like it. Hover, keyboard focus and disabled are visible.
- Every field has a label. An error says what to do.
- Color is never the only sign.
- It works in a window 360 pixels wide, without scrolling sideways.
- No decoration that the project does not use.
- No invented numbers, customers or quotes. Mark sample data as "sample".
