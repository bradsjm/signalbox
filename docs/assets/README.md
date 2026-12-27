# README assets

This directory holds the images that the root `README.md` references.

- `hero.svg` is the source file. Edit it directly and commit the change with the README.
- The PNG screenshots show the web UI in dark mode. They come from mock mode,
  which needs no gateway or Docker daemon:

  ```sh
  cd web && bun run dev:mock
  ```

  Open the UI in that mode, navigate to each page, and capture the window at
  2880 x 1800. Mock data lives in `web/src/mock/`, so a capture stays stable
  across reloads. The mock gateway resets its in-memory changes on reload.

Recapture a screenshot in the same commit when a page changes shape.
Keep the file names in this directory unchanged, because the README links to them.
