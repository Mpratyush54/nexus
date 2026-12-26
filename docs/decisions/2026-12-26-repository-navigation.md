# Repository navigation

## Context

The repository contains several clients and a mixture of film projects and Go demo programs. The frontend readme described the starter template.

## Decision

Use a root directory map with separate guides in the frontend and video folders. Group the product spec and launch plan under `docs/plans/`. Leave both implementation plans at the root because historical references and CLI messages point there.

## Alternatives

Relocating clients and films would require auditing build scripts, Go imports and relative asset paths.

## Why

Local guides let contributors find the right entry point while retaining current build and deployment paths.

## Consequences

Update the maps when projects are added or renamed. Keep original film sources separate from the website's published media.
