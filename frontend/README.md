# Nexus frontend

This directory contains the React and TypeScript app and the marketing site. The [standalone dashboard](../web/) has its own setup.

Run these commands from `frontend/` with Node.js and npm installed.

```sh
npm ci
npm run dev
```

Run `npm test` for the [component tests](tests/), `npm run lint` for Oxlint and `npm run build` to type-check, bundle and [prerender pages](scripts/prerender.tsx). Use `npm run preview` to inspect the built site.

## Where to edit

- Start with [the app entry point](src/main.tsx), [routes](src/routes/) and [pages](src/pages/).
- Find shared UI in [components](src/components/), data access in [api](src/api/) and sign-in logic in [auth](src/auth/).
- Change landing page code in [src/landing](src/landing/). Its published media lives in [public/landing](public/landing/). Editable film projects live under [videos](../videos/).
- Review the [design notes](DESIGN.md) and [package scripts](package.json) before regenerating brand assets.
