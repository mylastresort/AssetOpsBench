# AssetOps Client

React client for the AssetOpsBench stack. It mirrors the `assetops-tui` surface:
Ollama model browsing, install/delete/use actions, Docker Compose stack controls,
and streaming agent chat.

## Local development

```bash
cd assetops-client
npm install
npm run dev
```

The Vite app runs on <http://localhost:5173> and proxies API requests to the
Node server on <http://localhost:4174>.

Useful environment variables:

| Name | Default |
| --- | --- |
| `ASSETOPS_PROJECT_ROOT` | parent directory of `assetops-client` |
| `OLLAMA_HOST` | `http://localhost:21434` |
| `LITELLM_BASE_URL` | `http://localhost:4000` |
| `LITELLM_API_KEY` | `sk-local` |
| `COUCHDB_URL` | `http://localhost:5984` |

## Docker Compose

From the repository root:

```bash
docker compose up -d assetops-client
```

The service is published at <http://localhost:4174>.
