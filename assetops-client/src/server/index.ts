import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import express, { type NextFunction, type Request, type Response } from "express";

import type {
  AgentName,
  AppConfig,
  ModelEntry,
  PullProgress,
  StackStatus,
} from "../lib/types.js";

const __filename = fileURLToPath(import.meta.url);
const __dirname = path.dirname(__filename);

const agents: AgentName[] = [
  "plan-execute",
  "claude-agent",
  "openai-agent",
  "deep-agent",
  "stirrup-agent",
  "opencode-agent",
  "direct-llm-agent",
];

const knownModels = [
  {
    name: "qwen2.5:7b",
    description: "Best tool-calling at 8 GB VRAM - AssetOpsBench top pick",
    tags: ["tool-use", "agent"],
  },
  {
    name: "qwen3:8b",
    description: "Qwen3 with thinking mode toggle (/think, /no_think)",
    tags: ["tool-use", "reasoning"],
  },
  {
    name: "qwen2.5:14b",
    description: "Stronger planning, needs about 8 GB VRAM Q4",
    tags: ["tool-use"],
  },
  {
    name: "granite3.3:8b",
    description: "IBM model - same org as AssetOpsBench",
    tags: ["enterprise", "tool-use"],
  },
  {
    name: "granite3.1-dense:8b",
    description: "IBM Granite 3.1 - benchmarked in AssetOpsBench paper",
    tags: ["enterprise"],
  },
  {
    name: "granite4.0-dense:8b",
    description: "IBM Granite 4.0 - hybrid Mamba-2/transformer",
    tags: ["enterprise"],
  },
  {
    name: "llama3.1:8b",
    description: "Meta Llama 3.1 - solid baseline",
    tags: ["general"],
  },
  {
    name: "llama3.1:70b",
    description: "Meta Llama 3.1 70B - needs about 40 GB VRAM",
    tags: ["large"],
  },
  {
    name: "llama4:scout",
    description: "10M context MoE - needs about 55 GB VRAM Q4",
    tags: ["large", "multimodal"],
  },
  {
    name: "mistral:7b",
    description: "Fast general-purpose model",
    tags: ["general"],
  },
  {
    name: "mistral-small3.1",
    description: "Near-70B quality at 14 GB - function calling",
    tags: ["tool-use"],
  },
  {
    name: "phi4-mini",
    description: "Microsoft Phi-4 Mini 3.8B - compact, tool capable",
    tags: ["compact"],
  },
  {
    name: "phi4:14b",
    description: "Microsoft Phi-4 - strong structured reasoning",
    tags: ["reasoning"],
  },
  {
    name: "deepseek-r1:7b",
    description: "Chain-of-thought reasoning model",
    tags: ["reasoning"],
  },
  {
    name: "gemma4:e4b",
    description: "Google Gemma 4 - vision plus tool calling",
    tags: ["multimodal", "tool-use"],
  },
  {
    name: "nomic-embed-text",
    description: "Embedding model for RAG pipelines",
    tags: ["embedding"],
  },
];

type OllamaModel = {
  name: string;
  modified_at?: string;
  size?: number;
  digest?: string;
  details?: {
    family?: string;
    parameter_size?: string;
    quantization_level?: string;
  };
};

type AsyncRoute = (
  req: Request,
  res: Response,
  next: NextFunction,
) => Promise<void>;

const app = express();
const port = Number(process.env.PORT ?? 4174);

app.use(express.json({ limit: "64kb" }));

function route(handler: AsyncRoute) {
  return (req: Request, res: Response, next: NextFunction) => {
    handler(req, res, next).catch(next);
  };
}

function env(name: string, fallback: string) {
  const value = process.env[name];
  return value && value.trim() ? value : fallback;
}

function findProjectRoot() {
  const explicit = process.env.ASSETOPS_PROJECT_ROOT;
  if (explicit) {
    return path.resolve(explicit);
  }

  const candidates = [
    path.resolve(process.cwd(), ".."),
    process.cwd(),
    path.resolve(__dirname, "../../.."),
  ];

  for (const candidate of candidates) {
    if (fs.existsSync(path.join(candidate, "pyproject.toml"))) {
      return candidate;
    }
  }

  let current = process.cwd();
  for (;;) {
    if (
      fs.existsSync(path.join(current, "pyproject.toml")) ||
      fs.existsSync(path.join(current, "Makefile"))
    ) {
      return current;
    }
    const parent = path.dirname(current);
    if (parent === current) {
      return process.cwd();
    }
    current = parent;
  }
}

function getConfig(): AppConfig {
  return {
    agents,
    defaultAgent: "plan-execute",
    defaultModel: "litellm_proxy/qwen2.5:7b",
    endpoints: {
      ollama: env("OLLAMA_HOST", "http://localhost:21434"),
      litellm: env("LITELLM_BASE_URL", "http://localhost:4000"),
      couchdb: env("COUCHDB_URL", "http://localhost:5984"),
    },
    projectRoot: findProjectRoot(),
  };
}

function jsonError(error: unknown) {
  if (error instanceof Error) {
    return error.message;
  }
  return String(error);
}

async function readOllamaModels(): Promise<OllamaModel[]> {
  const url = `${getConfig().endpoints.ollama.replace(/\/$/, "")}/api/tags`;
  const response = await fetch(url);
  if (!response.ok) {
    const text = await response.text();
    throw new Error(`Ollama tags failed (${response.status}): ${text}`);
  }
  const payload = (await response.json()) as { models?: OllamaModel[] };
  return Array.isArray(payload.models) ? payload.models : [];
}

function buildModelEntries(installed: OllamaModel[]): ModelEntry[] {
  const byName = new Map(installed.map((model) => [model.name, model]));
  const seen = new Set<string>();

  const entries = knownModels.map((model) => {
    seen.add(model.name);
    const info = byName.get(model.name);
    return toModelEntry(model.name, model.description, model.tags, info);
  });

  for (const model of installed) {
    if (!seen.has(model.name)) {
      entries.push(toModelEntry(model.name, "(local)", ["local"], model));
    }
  }

  return entries;
}

function toModelEntry(
  name: string,
  description: string,
  tags: string[],
  info?: OllamaModel,
): ModelEntry {
  return {
    name,
    description,
    tags,
    installed: Boolean(info),
    modifiedAt: info?.modified_at,
    size: info?.size,
    digest: info?.digest,
    family: info?.details?.family,
    parameterSize: info?.details?.parameter_size,
    quantization: info?.details?.quantization_level,
  };
}

function runBuffered(command: string, args: string[], cwd: string) {
  return new Promise<{ stdout: string; stderr: string }>((resolve, reject) => {
    const child = spawn(command, args, {
      cwd,
      env: process.env,
    });
    let stdout = "";
    let stderr = "";

    child.stdout.setEncoding("utf8");
    child.stderr.setEncoding("utf8");
    child.stdout.on("data", (chunk: string) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk: string) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("close", (code) => {
      if (code === 0) {
        resolve({ stdout, stderr });
        return;
      }
      reject(
        new Error(
          stderr.trim() || `${command} ${args.join(" ")} exited with ${code}`,
        ),
      );
    });
  });
}

async function readStackStatus(): Promise<StackStatus> {
  const cwd = getConfig().projectRoot;

  try {
    const { stdout } = await runBuffered(
      "docker",
      ["compose", "ps", "--format", "json"],
      cwd,
    );
    const services = stdout
      .trim()
      .split(/\r?\n/)
      .filter(Boolean)
      .map((line) => JSON.parse(line) as Record<string, string>)
      .map((service) => ({
        name: service.Name || service.Names || service.Service || "",
        state: service.State || "",
        health: service.Health || "",
        ports: service.Ports || "",
      }))
      .filter((service) => service.name);

    return { services, raw: stdout };
  } catch {
    const { stdout } = await runBuffered(
      "docker",
      [
        "compose",
        "ps",
        "--format",
        "table {{.Name}}\t{{.State}}\t{{.Health}}\t{{.Ports}}",
      ],
      cwd,
    );

    const services = stdout
      .trim()
      .split(/\r?\n/)
      .slice(1)
      .map((line) => {
        const [name = "", state = "", health = "", ports = ""] = line
          .trim()
          .split(/\s{2,}/);
        return { name, state, health, ports };
      })
      .filter((service) => service.name);

    return { services, raw: stdout };
  }
}

function sendNdjson(res: Response, payload: unknown) {
  res.write(`${JSON.stringify(payload)}\n`);
}

function sendSse(res: Response, event: string, payload: unknown) {
  res.write(`event: ${event}\n`);
  res.write(`data: ${JSON.stringify(payload)}\n\n`);
}

function writeChunkedLines(
  stream: NodeJS.ReadableStream,
  onLine: (line: string) => void,
) {
  let buffer = "";
  stream.setEncoding("utf8");
  stream.on("data", (chunk: string) => {
    buffer += chunk;
    const lines = buffer.split(/\r?\n/);
    buffer = lines.pop() ?? "";
    for (const line of lines) {
      onLine(line);
    }
  });
  stream.on("end", () => {
    if (buffer) {
      onLine(buffer);
    }
  });
}

function buildAgentEnv() {
  const config = getConfig();
  return {
    ...process.env,
    LITELLM_BASE_URL: config.endpoints.litellm,
    LITELLM_API_KEY: env("LITELLM_API_KEY", env("LITELLM_MASTER_KEY", "sk-local")),
    COUCHDB_URL: config.endpoints.couchdb,
    UV_CACHE_DIR: env("UV_CACHE_DIR", "/tmp/assetopsbench-uv-cache"),
    UV_LINK_MODE: env("UV_LINK_MODE", "copy"),
  };
}

app.get("/api/health", (_req, res) => {
  res.json({ ok: true });
});

app.get("/api/config", (_req, res) => {
  res.json(getConfig());
});

app.get(
  "/api/models",
  route(async (_req, res) => {
    const installed = await readOllamaModels();
    res.json({ models: buildModelEntries(installed) });
  }),
);

app.post(
  "/api/models/delete",
  route(async (req, res) => {
    const name = String(req.body?.name ?? "").trim();
    if (!name) {
      res.status(400).json({ error: "model name is required" });
      return;
    }

    const url = `${getConfig().endpoints.ollama.replace(/\/$/, "")}/api/delete`;
    const response = await fetch(url, {
      method: "DELETE",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ name }),
    });
    if (!response.ok) {
      const text = await response.text();
      throw new Error(`Ollama delete failed (${response.status}): ${text}`);
    }
    res.json({ ok: true });
  }),
);

app.get(
  "/api/models/pull",
  route(async (req, res) => {
    const name = String(req.query.name ?? "").trim();
    if (!name) {
      res.status(400).json({ error: "model name is required" });
      return;
    }

    const controller = new AbortController();
    req.on("close", () => controller.abort());

    res.writeHead(200, {
      "Content-Type": "text/event-stream",
      "Cache-Control": "no-cache, no-transform",
      Connection: "keep-alive",
      "X-Accel-Buffering": "no",
    });

    const url = `${getConfig().endpoints.ollama.replace(/\/$/, "")}/api/pull`;
    const response = await fetch(url, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify({ name, stream: true }),
      signal: controller.signal,
    });

    if (!response.ok || !response.body) {
      const text = await response.text();
      sendSse(res, "fail", `Ollama pull failed (${response.status}): ${text}`);
      res.end();
      return;
    }

    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    let buffer = "";

    for (;;) {
      const { value, done } = await reader.read();
      if (done) {
        break;
      }
      buffer += decoder.decode(value, { stream: true });
      const lines = buffer.split(/\r?\n/);
      buffer = lines.pop() ?? "";
      for (const line of lines) {
        if (!line.trim()) {
          continue;
        }
        const progress = JSON.parse(line) as PullProgress;
        if (progress.error) {
          sendSse(res, "fail", progress.error);
          res.end();
          return;
        }
        sendSse(res, "progress", progress);
        if (progress.status === "success") {
          sendSse(res, "done", { ok: true });
          res.end();
          return;
        }
      }
    }

    sendSse(res, "done", { ok: true });
    res.end();
  }),
);

app.get(
  "/api/stack",
  route(async (_req, res) => {
    res.json(await readStackStatus());
  }),
);

app.post(
  "/api/stack/:op",
  route(async (req, res) => {
    const op = String(req.params.op ?? "");
    const argsByOp: Record<string, string[]> = {
      up: ["compose", "up", "-d"],
      down: ["compose", "down"],
      stop: ["compose", "stop"],
      pause: ["compose", "pause"],
      unpause: ["compose", "unpause"],
    };

    const args = argsByOp[op];
    if (!args) {
      res.status(400).json({ error: `unknown stack operation: ${op}` });
      return;
    }

    await runBuffered("docker", args, getConfig().projectRoot);
    res.json(await readStackStatus());
  }),
);

app.post("/api/chat", (req, res) => {
  const query = String(req.body?.query ?? "").trim();
  const agent = String(req.body?.agent ?? "plan-execute") as AgentName;
  const model = String(req.body?.model ?? "litellm_proxy/qwen2.5:7b").trim();

  if (!query) {
    res.status(400).json({ error: "query is required" });
    return;
  }
  if (!agents.includes(agent)) {
    res.status(400).json({ error: `unknown agent: ${agent}` });
    return;
  }
  if (!model) {
    res.status(400).json({ error: "model is required" });
    return;
  }

  res.writeHead(200, {
    "Content-Type": "application/x-ndjson; charset=utf-8",
    "Cache-Control": "no-cache, no-transform",
    "X-Accel-Buffering": "no",
  });

  const started = Date.now();
  const child = spawn(
    "uv",
    [
      "run",
      agent,
      "--model-id",
      model,
      "--show-plan",
      "--show-trajectory",
      query,
    ],
    {
      cwd: getConfig().projectRoot,
      env: buildAgentEnv(),
    },
  );

  let closed = false;
  req.on("close", () => {
    if (!closed) {
      child.kill("SIGTERM");
    }
  });

  writeChunkedLines(child.stdout, (line) => {
    sendNdjson(res, { type: "line", stream: "stdout", text: line });
  });
  writeChunkedLines(child.stderr, (line) => {
    sendNdjson(res, { type: "line", stream: "stderr", text: line });
  });

  child.on("error", (error) => {
    sendNdjson(res, { type: "error", text: error.message });
  });

  child.on("close", (code) => {
    closed = true;
    sendNdjson(res, {
      type: "done",
      code,
      durationMs: Date.now() - started,
    });
    res.end();
  });
});

app.use((error: unknown, _req: Request, res: Response, _next: NextFunction) => {
  if (res.headersSent) {
    res.end();
    return;
  }
  res.status(500).json({ error: jsonError(error) });
});

const staticDir = [
  path.resolve(__dirname, "../../../dist"),
  path.resolve(__dirname, "../dist"),
  path.resolve(process.cwd(), "dist"),
].find((candidate) => fs.existsSync(candidate));
if (staticDir) {
  app.use(express.static(staticDir));
  app.get(/.*/, (_req, res) => {
    res.sendFile(path.join(staticDir, "index.html"));
  });
}

app.listen(port, "0.0.0.0", () => {
  console.log(`assetops-client listening on ${port}`);
});
