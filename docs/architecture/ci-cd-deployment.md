# CI/CD Deployment to Fly.io via GitHub Actions

This document outlines the Continuous Integration and Continuous Deployment (CI/CD) pipeline for the Go server component of the **KPI Personalized Schedule Platform**, targeting **Fly.io Fly Machines**.

---

Fly.io operates on an API- and CLI-centric architecture rather than offering native Git repository triggers from its web dashboard. Automated testing and deployments are therefore orchestrated through **GitHub Actions**:

1. **Pull Request Tests**: [`.github/workflows/test.yml`](../../.github/workflows/test.yml) - Runs Go unit tests on PR creation and every subsequent push to the PR.
2. **Main Branch Deployment**: [`.github/workflows/fly-deploy.yml`](../../.github/workflows/fly-deploy.yml) - Continuously deploys directly to Fly.io on pushes to `main` (without re-running tests on merge).


```
   [ Push to main ]
          │
          ▼
┌──────────────────┐
│  Path Filter     │ (apps/server/** or fly-deploy.yml)
└─────────┬────────┘
          │
          ▼
┌──────────────────┐
│   Job: deploy    │ ──► [ superfly/flyctl-actions ]
└─────────┬────────┘
          │
          ▼
┌──────────────────┐
│  Fly.io Remote   │ ──► Builds Docker image & deploys
│     Builder      │     to Fly Machines (scale-to-zero)
└──────────────────┘
```

---

## 2. Pull Request Test Workflow (`test.yml`)

The [`.github/workflows/test.yml`](../../.github/workflows/test.yml) workflow provides automated testing for PRs:
- **Trigger**: Runs on `pull_request` targeting `main` (automatically handles PR opening and any new pushes to the PR branch).
- **Scope**: Filtered to `apps/server/**` and `.github/workflows/test.yml`.
- **Concurrency**: Grouped per branch (`tests-${{ github.ref }}`) with `cancel-in-progress: true` so rapid pushes cancel stale test runs and immediately test the newest commit.
- **Goal**: Guarantees that code is thoroughly tested before it can be merged into `main`.

---

## 3. Deployment Workflow Trigger Conditions & Monorepo Optimization


Because this repository is a monorepo containing both the backend Go server (`apps/server`) and the Chrome extension (`apps/extension`), deployments are scoped using GitHub Actions path filters:

- **Branches**: `main`
- **Paths**:
  - `apps/server/**` (server source code, `go.mod`, `go.sum`, `fly.toml`, `Dockerfile`)
  - `.github/workflows/fly-deploy.yml` (pipeline configuration changes)
- **Manual Trigger**: `workflow_dispatch` is enabled to allow manual redeployments from the GitHub Actions tab without requiring an empty commit.

Changes solely touching `apps/extension/**`, root documentation (`docs/**`), or root assets will **not** trigger redundant Fly.io deployments.

---

## 4. Pipeline Stages

### `deploy`
- **No Test Gate on Merge**: Tests are intentionally not re-run in `fly-deploy.yml`; unit tests are handled on pull requests via `test.yml` so merges to `main` deploy immediately without being blocked by redundant or failing test runs. (The Docker build in Fly's remote builder still runs `go build`, so compilation errors will fail the deploy.)
- **Runner**: `ubuntu-latest`
- **Flyctl Installation**: Uses `superfly/flyctl-actions/setup-flyctl@master`.
- **Execution**: Runs inside `apps/server/`:
  ```bash
  flyctl deploy --remote-only
  ```
- **Remote Builders**: The `--remote-only` flag delegates Docker container building to Fly's hosted remote builders. This avoids Docker daemon dependencies on the GitHub runner, leverages remote layer caching, and ensures native target architecture compatibility.
- **Concurrency**: Grouped under `fly-deploy` with `cancel-in-progress: false` to ensure deployments queue sequentially and prevent machine race conditions.

---

## 5. Setup Guide: Configuring `FLY_API_TOKEN`

To authorize GitHub Actions to deploy to your Fly.io organization/app:

### Step 1: Generate a Fly Deploy Token
From your terminal within the server directory:
```bash
cd apps/server
flyctl tokens create deploy
```
*Alternatively, specify the app explicitly:*
```bash
flyctl tokens create deploy -a kpi-schedule
```
Or generate one via the **Fly.io Web Dashboard** under your app's or organization's access tokens section.

### Step 2: Store in GitHub Repository Secrets
1. Navigate to your GitHub repository: `https://github.com/<owner>/kpi-schedule/settings/secrets/actions`.
2. Click **New repository secret**.
3. Name: `FLY_API_TOKEN`
4. Secret: Paste the deploy token generated in Step 1.
5. Click **Add secret**.

---

## 6. Rollback & Manual Deployments

### Manual Redeploy via GitHub Actions
1. Open the repository on GitHub.
2. Click the **Actions** tab.
3. Select **Deploy to Fly.io** in the left sidebar.
4. Click **Run workflow** -> Select branch `main` -> Click **Run workflow**.

### Direct CLI Deployment (Emergency Fallback)
If GitHub Actions is unavailable:
```bash
cd apps/server
flyctl deploy --remote-only
```
