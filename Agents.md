# MogTrade Engine

## Project Description

This project implements a trading platform's engine called MogTrade. It exposes a RESTful API for frontends and clients to connect to and permit users place trade orders on the connected stock market exchanges.

## Project Structure

The project is divided into golang modules under the following directories

- **`app`**: Contains code for running the main entrypoint executable, which uses an IoC Container and GIN framework to host the API server.
- **`core`**: Contains core library interfaces which can be used everywhere else.
- **`infra`**: This library module contains code for integrating external systems, in other words, implementation details of `core` abstractions for communicating with external systems.
- **`services`**: This module contains service functions for business core logic.

The project also contains the `go.work` and `go.sum` files which link the different modules together.

## Development Tools

This project uses several popular development tools like

- **`sqlc`**: For generating domain data models and query functions
- **`smithy`**: For creating and managing REST api documentation.
- **`air`**: For running local development application. It's description can be found in the .air.toml

## Build and test commands

Use the standard golang commands for running and testing

## Code style

- Never use `interface{}` type, but the `any` type where needed.
- Use the `new(any)` built-in function that returns a pointer to the value passed, to obtain a pointer to a value.

## Ignored files

The following files/directories should not be accessed at all costs

- **`.vfox`**: This folder contains sdk symlinks managed by the Version fox sdk manager.
- **`app/cmd/.env`**: This file contains secret values which should not be exposed. For this, all agents are therefore forbidden from looking into this file. However, an example of this file also exists in the same directory: (**`app/cmd/.env.example`**) for variable reference names.
- Also ignore all files listed in the .gitignore files

## Conventions

- Generated identifiers are ULID values.
- Use the `contract.IdGeneratorFunc` function for creating IDs
- Use golang-migrate to generate the files for migration schemas. All schemas should be under the `infra/scripts/migrations` directory and must be in sequence. Here is an example command `migrate create -ext sql -dir infra/scripts/migrations -seq migration-name`
- Never use goose conventions in migration scripts. Up migration scripts should be in the `<version_identifier>.up.sql` script and the down scripts should be in the `<version_identifier>.down.sql` fil for a particular migration. For example, for the migration with version 5 and name `some_identifier_name` there would be migration files as follows: `000005_some_identifier_name.up.sql` and `000005_some_identifier_name.down.sql`. Again, ALWAYS put the down script in the `*.down.sql` file and the up script in the `*.up.sql` file. NEVER USE GOOSE conventions!

### Generating API spec

- Use the command `go run build_specs.go` to generate/update openapi specs from the smithy documetation.

### Branch Naming Convention

Always create a new git branch for each feature or bugfix before beginning work. Use descriptive branch names following the convention: `feat/<feature-name>`, `fix/<bug-description>`, or `refactor/<refactor-purpose>`. Never commit directly to the `main` or `master` branch. Open a Pull Request against `main` after completing the feature/bugfix and ensure all tests pass.

### Branch Creation Workflow

## Commit Message Convention

Use conventional commit messages following the format:
`type(scope): description`

Where `type` is one of:

- `feat`: A new feature
- `fix`: A bug fix
- `refactor`: A code refactor
- `docs`: Documentation changes
- `style`: Code style changes (formatting, missing semicolons, etc.)
- `test`: Adding missing tests
- `chore`: Routine maintenance tasks

The `scope` is optional and should denote the area of the codebase (e.g., `auth`, `api`, `infra`).

Example commit messages:

- `feat(auth): add JWT authentication middleware`
- `fix(api): resolve rate limiting issue`
- `refactor(core): improve user query performance`
- `docs(readme): update contribution guidelines`

Ensure each commit addresses a single concern and is logically separate from other changes.

1. Create a new branch: `git checkout -b feat/your-feature-name`
2. Implement the feature/bugfix
3. Commit changes with descriptive messages
4. Push the branch: `git push origin feat/your-feature-name`
5. Open a Pull Request against `main`
6. Address code review feedback
7. Merge Pull Request after approval

## Knowledge base management

- All research notes, plans and findings should be stored in the MogTrade obsidian vault as knowledge base
- Always refresh yourself with the latest (working branch) working knowledge in the MogTrade obsidian vault knowledge base.
- When starting a new feature create a git branch as well as a corresponding obsidian branch when needed for storing and referencing knowledge.
- When making a note in the knowledge base, always reference the central note called `architecture.md`.
- When documenting flows in the knowledge base, always make illustrations using mermaid diagrams as much as possible.
