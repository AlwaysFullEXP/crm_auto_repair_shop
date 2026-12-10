# Repository Guidelines

## Architecture Documentation

Read [ARCHITECTURE.md](ARCHITECTURE.md) before making changes. Update it in the same change whenever you add functionality. Describe the affected components, API routes, database tables or migrations, and user workflows as applicable. Update existing sections when behavior changes.

## Backlog

When you complete a task from [CRM_BACKLOG.md](CRM_BACKLOG.md), mark it as completed in that file as part of the same change.

## Project Structure

The Go server and storage code live in the repository root. React source and styles live in `frontend/src/`. Vite builds into `frontend/dist/`, and the server stores local data in `data/shop.sqlite3`. See [README.md](README.md) for prerequisites and startup instructions.

## Build, Test, and Development

- `npm --prefix frontend ci` installs frontend dependencies.
- `npm --prefix frontend run build` builds the React interface.
- `go run .` starts the local Go server from the repository root.
- `npm --prefix frontend run dev` starts Vite for frontend development with the Go server running separately.
- `go test ./...` runs Go tests. For documentation-only changes, run `git diff --check`.

## Docker Delivery

The final deliverable is the Docker image built from the repository with Docker Compose. After the relevant tests pass, run `docker compose build` and report any blocker. In the final chat response, show `docker compose up --build -d` to build and start with the current source, and `docker compose up --no-build -d` to start with an image already built or loaded.

## Coding Style and Testing

Format Go files with `gofmt` and follow the existing two-space indentation in JSX and CSS. Use descriptive names for files and components. Go tests use the standard `testing` package in `*_test.go` files. Add focused regression coverage when changing storage, migrations, or order history.

Whenever you add functionality, run the relevant automated tests before marking the task complete. Run `go test ./...` for Go changes and the applicable frontend tests for UI changes. If a test cannot run, report the blocker.

After implementing and testing changes, create a dated UTF-8 `.txt` file for the user. Summarize the changes and include any required setup, steps to verify each change manually, and the expected results. Link to the file in the final response.

## Commits and Pull Requests

The history contains one commit, `Initial commit`. Use short, imperative subjects for future commits, such as `Document local setup`. In each pull request, explain what changed and why, summarize verification, link the issue if one exists, and include screenshots when the change affects a user interface.
