---
"muxon": patch
---

The desktop app no longer freezes when a project is on a network drive that is slow or can't be reached. The project stays in the list with the note "Can't be reached now", and works again by itself when the drive is back. Sending a goal or opening a project there waits in the background, and you can cancel it. In the CLI too, such a folder no longer holds up goals in other folders.
