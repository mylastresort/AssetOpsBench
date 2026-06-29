import {
  Check,
  ChevronDown,
  CircleDot,
  Download,
  Pause,
  Play,
  RefreshCw,
  Send,
  Square,
  TerminalSquare,
  Trash2,
  Zap,
} from "lucide-react";
import type { ReactNode } from "react";
import { useEffect, useMemo, useRef, useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Progress } from "@/components/ui/progress";
import { ScrollArea } from "@/components/ui/scroll-area";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Separator } from "@/components/ui/separator";
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import {
  Tooltip,
  TooltipContent,
  TooltipProvider,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import type {
  AgentName,
  AppConfig,
  ChatEvent,
  ModelEntry,
  PullProgress,
  StackStatus,
} from "@/lib/types";
import { cn } from "@/lib/utils";

type Filter = "all" | "installed";
type ChatLine = {
  id: string;
  role: "user" | "agent" | "error" | "meta";
  text: string;
};

const initialConfig: AppConfig = {
  agents: ["plan-execute"],
  defaultAgent: "plan-execute",
  defaultModel: "litellm_proxy/qwen2.5:7b",
  endpoints: {
    ollama: "",
    litellm: "",
    couchdb: "",
  },
  projectRoot: "",
};

async function apiJson<T>(url: string, init?: RequestInit): Promise<T> {
  const response = await fetch(url, {
    ...init,
    headers: {
      "content-type": "application/json",
      ...init?.headers,
    },
  });
  if (!response.ok) {
    const text = await response.text();
    throw new Error(text || `${response.status} ${response.statusText}`);
  }
  return (await response.json()) as T;
}

function modelIdFor(name: string) {
  return `litellm_proxy/${name.includes(":") ? name : `${name}:latest`}`;
}

function shortModelId(model: string) {
  return model.replace(/^litellm_proxy\//, "").replace(/^watsonx\//, "");
}

function formatBytes(value?: number) {
  if (!value) {
    return "";
  }
  if (value >= 1 << 30) {
    return `${(value / (1 << 30)).toFixed(1)} GB`;
  }
  if (value >= 1 << 20) {
    return `${Math.round(value / (1 << 20))} MB`;
  }
  return `${value} B`;
}

function stateTone(state: string) {
  const normalized = state.toLowerCase();
  if (normalized === "running") {
    return "text-emerald-300";
  }
  if (normalized === "paused") {
    return "text-amber-300";
  }
  if (normalized === "exited" || normalized === "dead") {
    return "text-rose-300";
  }
  return "text-muted-foreground";
}

function percent(progress?: PullProgress) {
  if (!progress?.total || !progress.completed) {
    return undefined;
  }
  return Math.round((progress.completed * 100) / progress.total);
}

function id() {
  return `${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

export function App() {
  const [config, setConfig] = useState<AppConfig>(initialConfig);
  const [models, setModels] = useState<ModelEntry[]>([]);
  const [stack, setStack] = useState<StackStatus>({ services: [], raw: "" });
  const [filter, setFilter] = useState<Filter>("all");
  const [selectedAgent, setSelectedAgent] =
    useState<AgentName>("plan-execute");
  const [selectedModel, setSelectedModel] = useState("litellm_proxy/qwen2.5:7b");
  const [pulling, setPulling] = useState<Record<string, PullProgress>>({});
  const [stackBusy, setStackBusy] = useState<string | null>(null);
  const [modelsBusy, setModelsBusy] = useState(false);
  const [input, setInput] = useState("");
  const [chat, setChat] = useState<ChatLine[]>([]);
  const [running, setRunning] = useState(false);
  const [status, setStatus] = useState("assetops");
  const bottomRef = useRef<HTMLDivElement>(null);

  const installedModels = useMemo(
    () => models.filter((model) => model.installed),
    [models],
  );

  const visibleModels = useMemo(
    () =>
      filter === "installed"
        ? models.filter((model) => model.installed)
        : models,
    [filter, models],
  );

  const modelOptions = useMemo(() => {
    const values = new Set<string>([selectedModel]);
    for (const model of installedModels) {
      values.add(modelIdFor(model.name));
    }
    return Array.from(values);
  }, [installedModels, selectedModel]);

  async function refreshConfig() {
    const next = await apiJson<AppConfig>("/api/config");
    setConfig(next);
    setSelectedAgent(next.defaultAgent);
    setSelectedModel(next.defaultModel);
  }

  async function refreshModels() {
    setModelsBusy(true);
    try {
      const payload = await apiJson<{ models: ModelEntry[] }>("/api/models");
      setModels(payload.models);
    } catch (error) {
      setStatus(error instanceof Error ? error.message : String(error));
    } finally {
      setModelsBusy(false);
    }
  }

  async function refreshStack() {
    try {
      setStack(await apiJson<StackStatus>("/api/stack"));
    } catch (error) {
      setStatus(error instanceof Error ? error.message : String(error));
    }
  }

  useEffect(() => {
    void refreshConfig();
    void refreshModels();
    void refreshStack();
    const timer = window.setInterval(() => {
      void refreshStack();
    }, 5000);
    return () => window.clearInterval(timer);
  }, []);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ block: "end" });
  }, [chat, running]);

  function append(line: Omit<ChatLine, "id">) {
    setChat((current) => [...current, { ...line, id: id() }]);
  }

  function pullModel(name: string) {
    setPulling((current) => ({
      ...current,
      [name]: { status: "starting" },
    }));
    setStatus(`pulling ${name}`);

    const source = new EventSource(
      `/api/models/pull?name=${encodeURIComponent(name)}`,
    );

    source.addEventListener("progress", (event) => {
      const progress = JSON.parse((event as MessageEvent).data) as PullProgress;
      setPulling((current) => ({ ...current, [name]: progress }));
    });

    source.addEventListener("done", () => {
      source.close();
      setPulling((current) => {
        const next = { ...current };
        delete next[name];
        return next;
      });
      setStatus(`pulled ${name}`);
      void refreshModels();
    });

    source.addEventListener("fail", (event) => {
      source.close();
      setPulling((current) => {
        const next = { ...current };
        delete next[name];
        return next;
      });
      const raw = (event as MessageEvent).data;
      const message = raw ? (JSON.parse(raw) as string) : `pull failed: ${name}`;
      setStatus(message);
    });
  }

  async function deleteModel(name: string) {
    setStatus(`deleting ${name}`);
    try {
      await apiJson("/api/models/delete", {
        method: "POST",
        body: JSON.stringify({ name }),
      });
      setStatus(`deleted ${name}`);
      await refreshModels();
    } catch (error) {
      setStatus(error instanceof Error ? error.message : String(error));
    }
  }

  async function stackOp(op: string) {
    setStackBusy(op);
    setStatus(`${op} stack`);
    try {
      setStack(await apiJson<StackStatus>(`/api/stack/${op}`, { method: "POST" }));
      setStatus(`stack ${op} complete`);
    } catch (error) {
      setStatus(error instanceof Error ? error.message : String(error));
    } finally {
      setStackBusy(null);
    }
  }

  async function sendChat() {
    const query = input.trim();
    if (!query || running) {
      return;
    }

    setInput("");
    setRunning(true);
    append({ role: "user", text: query });
    append({
      role: "meta",
      text: `[${selectedAgent} @ ${shortModelId(selectedModel)}]`,
    });
    setStatus("running");

    try {
      const response = await fetch("/api/chat", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({
          query,
          agent: selectedAgent,
          model: selectedModel,
        }),
      });
      if (!response.ok || !response.body) {
        throw new Error(await response.text());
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
          const event = JSON.parse(line) as ChatEvent;
          if (event.type === "line") {
            append({
              role: event.stream === "stderr" ? "error" : "agent",
              text: event.text,
            });
          }
          if (event.type === "error") {
            append({ role: "error", text: event.text });
          }
          if (event.type === "done") {
            setStatus(
              event.code === 0
                ? `done in ${(event.durationMs / 1000).toFixed(1)}s`
                : `exited with ${event.code}`,
            );
          }
        }
      }
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      append({ role: "error", text: message });
      setStatus(message);
    } finally {
      setRunning(false);
    }
  }

  return (
    <TooltipProvider delayDuration={250}>
      <div className="h-[100dvh] overflow-hidden bg-background text-foreground">
        <header className="flex h-14 items-center justify-between border-b bg-card/70 px-3 sm:px-5">
          <div className="flex min-w-0 items-center gap-3">
            <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-primary text-primary-foreground">
              <TerminalSquare className="h-5 w-5" />
            </div>
            <div className="min-w-0">
              <h1 className="truncate text-base font-semibold">AssetOps Client</h1>
              <p className="truncate text-xs text-muted-foreground">
                {status}
              </p>
            </div>
          </div>
          <div className="hidden items-center gap-2 md:flex">
            <EndpointBadge label="LiteLLM" value={config.endpoints.litellm} />
            <EndpointBadge label="Ollama" value={config.endpoints.ollama} />
          </div>
        </header>

        <main className="grid h-[calc(100dvh-3.5rem)] min-h-0 grid-cols-1 overflow-y-auto lg:grid-cols-[330px_minmax(0,1fr)] lg:overflow-hidden">
          <aside className="h-[42dvh] min-h-0 overflow-hidden border-b bg-card/30 lg:h-full lg:border-b-0 lg:border-r">
            <div className="flex h-full flex-col">
              <div className="flex items-center justify-between gap-3 border-b p-3">
                <div className="min-w-0">
                  <h2 className="truncate text-sm font-semibold">Models</h2>
                  <p className="truncate text-xs text-muted-foreground">
                    {installedModels.length} installed
                  </p>
                </div>
                <TooltipButton
                  label="Refresh models"
                  icon={<RefreshCw className={cn("h-4 w-4", modelsBusy && "animate-spin")} />}
                  onClick={() => void refreshModels()}
                  disabled={modelsBusy}
                />
              </div>

              <div className="border-b p-3">
                <Tabs value={filter} onValueChange={(value) => setFilter(value as Filter)}>
                  <TabsList className="grid w-full grid-cols-2">
                    <TabsTrigger value="all">All</TabsTrigger>
                    <TabsTrigger value="installed">Installed</TabsTrigger>
                  </TabsList>
                </Tabs>
              </div>

              <ScrollArea className="min-h-0 flex-1">
                <div className="space-y-2 p-3">
                  {visibleModels.map((model) => (
                    <ModelRow
                      key={model.name}
                      model={model}
                      selected={selectedModel === modelIdFor(model.name)}
                      pulling={pulling[model.name]}
                      onUse={() => {
                        setSelectedModel(modelIdFor(model.name));
                        setStatus(`model ${model.name}`);
                      }}
                      onPull={() => pullModel(model.name)}
                      onDelete={() => void deleteModel(model.name)}
                    />
                  ))}
                </div>
              </ScrollArea>
            </div>
          </aside>

          <section className="grid min-h-0 grid-rows-[auto_minmax(0,1fr)] gap-3 p-3 sm:min-h-[58dvh] sm:p-4 lg:h-full lg:min-h-0">
            <Card className="min-h-0 overflow-hidden rounded-md border bg-card/80 shadow-none">
              <CardHeader className="flex flex-row items-center justify-between gap-3 space-y-0 p-3">
                <div className="min-w-0">
                  <CardTitle className="truncate text-sm">Stack</CardTitle>
                  <p className="truncate text-xs text-muted-foreground">
                    {config.projectRoot || "project root pending"}
                  </p>
                </div>
                <div className="flex shrink-0 items-center gap-1">
                  <TooltipButton
                    label="Start stack"
                    icon={<Play className="h-4 w-4" />}
                    onClick={() => void stackOp("up")}
                    disabled={Boolean(stackBusy)}
                  />
                  <TooltipButton
                    label="Stop stack"
                    icon={<Square className="h-4 w-4" />}
                    onClick={() => void stackOp("stop")}
                    disabled={Boolean(stackBusy)}
                  />
                  <TooltipButton
                    label="Pause stack"
                    icon={<Pause className="h-4 w-4" />}
                    onClick={() => void stackOp("pause")}
                    disabled={Boolean(stackBusy)}
                  />
                  <TooltipButton
                    label="Refresh stack"
                    icon={<RefreshCw className={cn("h-4 w-4", stackBusy && "animate-spin")} />}
                    onClick={() => void refreshStack()}
                    disabled={Boolean(stackBusy)}
                  />
                  <StackMore onRun={stackOp} disabled={Boolean(stackBusy)} />
                </div>
              </CardHeader>
              <CardContent className="p-3 pt-0">
                <div className="grid gap-2 md:grid-cols-3">
                  {stack.services.length ? (
                    stack.services.map((service) => (
                      <div
                        key={service.name}
                        className="min-w-0 rounded-md border bg-background/40 p-3"
                      >
                        <div className="flex min-w-0 items-center justify-between gap-2">
                          <span className="truncate font-mono text-xs">
                            {service.name}
                          </span>
                          <CircleDot className={cn("h-3.5 w-3.5 shrink-0", stateTone(service.state))} />
                        </div>
                        <div className="mt-2 flex items-center gap-2 text-xs">
                          <span className={cn("font-medium", stateTone(service.state))}>
                            {service.state || "unknown"}
                          </span>
                          {service.health ? (
                            <Badge variant="secondary" className="h-5 rounded-sm px-1.5 text-[11px]">
                              {service.health}
                            </Badge>
                          ) : null}
                        </div>
                      </div>
                    ))
                  ) : (
                    <div className="rounded-md border border-dashed p-3 text-sm text-muted-foreground md:col-span-3">
                      no services
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>

            <Card className="grid min-h-0 grid-rows-[auto_auto_minmax(0,1fr)_auto] overflow-hidden rounded-md border bg-card/80 shadow-none">
              <CardHeader className="space-y-3 p-3">
                <div className="flex flex-col gap-3 xl:flex-row xl:items-center xl:justify-between">
                  <div className="min-w-0">
                    <CardTitle className="truncate text-sm">Chat</CardTitle>
                    <p className="truncate text-xs text-muted-foreground">
                      {selectedAgent} @ {shortModelId(selectedModel)}
                    </p>
                  </div>
                  <div className="grid gap-2 sm:grid-cols-2 xl:w-[560px]">
                    <Select
                      value={selectedAgent}
                      onValueChange={(value) => setSelectedAgent(value as AgentName)}
                    >
                      <SelectTrigger className="h-9">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {config.agents.map((agent) => (
                          <SelectItem key={agent} value={agent}>
                            {agent}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <Select value={selectedModel} onValueChange={setSelectedModel}>
                      <SelectTrigger className="h-9">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {modelOptions.map((model) => (
                          <SelectItem key={model} value={model}>
                            {shortModelId(model)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                </div>
              </CardHeader>
              <Separator />
              <ScrollArea className="min-h-[240px] lg:min-h-0">
                <div className="space-y-2 p-3 font-mono text-sm">
                  {chat.length ? (
                    chat.map((line) => (
                      <ChatBubble key={line.id} line={line} />
                    ))
                  ) : (
                    <div className="rounded-md border border-dashed p-3 text-muted-foreground">
                      Ask a question...
                    </div>
                  )}
                  {running ? (
                    <div className="flex items-center gap-2 text-xs text-accent">
                      <Zap className="h-3.5 w-3.5 animate-pulse" />
                      running
                    </div>
                  ) : null}
                  <div ref={bottomRef} />
                </div>
              </ScrollArea>
              <div className="border-t p-3">
                <div className="grid gap-2 sm:grid-cols-[minmax(0,1fr)_auto]">
                  <Textarea
                    value={input}
                    onChange={(event) => setInput(event.target.value)}
                    onKeyDown={(event) => {
                      if (event.key === "Enter" && !event.shiftKey) {
                        event.preventDefault();
                        void sendChat();
                      }
                    }}
                    placeholder="Ask a question..."
                    className="min-h-[72px] resize-none rounded-md"
                    disabled={running}
                  />
                  <Button
                    className="h-full min-h-11 rounded-md"
                    onClick={() => void sendChat()}
                    disabled={running || !input.trim()}
                  >
                    <Send className="h-4 w-4" />
                    Send
                  </Button>
                </div>
              </div>
            </Card>
          </section>
        </main>
      </div>
    </TooltipProvider>
  );
}

function EndpointBadge({ label, value }: { label: string; value: string }) {
  return (
    <Badge variant="outline" className="max-w-[260px] rounded-sm px-2 py-1">
      <span className="mr-1 text-muted-foreground">{label}</span>
      <span className="truncate font-mono">{value || "pending"}</span>
    </Badge>
  );
}

function TooltipButton({
  label,
  icon,
  disabled,
  onClick,
}: {
  label: string;
  icon: ReactNode;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          type="button"
          variant="outline"
          size="icon"
          className="rounded-md"
          disabled={disabled}
          onClick={onClick}
        >
          {icon}
          <span className="sr-only">{label}</span>
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

function StackMore({
  disabled,
  onRun,
}: {
  disabled: boolean;
  onRun: (op: string) => Promise<void>;
}) {
  return (
    <Select onValueChange={(value) => void onRun(value)} disabled={disabled}>
      <SelectTrigger className="h-9 w-10 rounded-md px-0">
        <ChevronDown className="mx-auto h-4 w-4" />
      </SelectTrigger>
      <SelectContent align="end">
        <SelectItem value="unpause">unpause</SelectItem>
        <SelectItem value="down">down</SelectItem>
      </SelectContent>
    </Select>
  );
}

function ModelRow({
  model,
  selected,
  pulling,
  onUse,
  onPull,
  onDelete,
}: {
  model: ModelEntry;
  selected: boolean;
  pulling?: PullProgress;
  onUse: () => void;
  onPull: () => void;
  onDelete: () => void;
}) {
  const progress = percent(pulling);

  return (
    <div
      className={cn(
        "rounded-md border bg-background/40 p-3 transition-colors",
        selected && "border-primary bg-primary/10",
      )}
    >
      <div className="flex min-w-0 items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex min-w-0 items-center gap-2">
            {model.installed ? (
              <Check className="h-4 w-4 shrink-0 text-emerald-300" />
            ) : (
              <span className="h-4 w-4 shrink-0 rounded-full border border-muted-foreground/50" />
            )}
            <span className="truncate font-mono text-sm">{model.name}</span>
          </div>
          <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">
            {model.description}
          </p>
        </div>
        <Badge
          variant={model.installed ? "default" : "outline"}
          className="shrink-0 rounded-sm px-1.5 text-[11px]"
        >
          {model.installed ? "ready" : "remote"}
        </Badge>
      </div>

      <div className="mt-3 flex flex-wrap items-center gap-1.5">
        {model.tags.slice(0, 3).map((tag) => (
          <Badge key={tag} variant="secondary" className="rounded-sm px-1.5 text-[11px]">
            {tag}
          </Badge>
        ))}
        {model.size ? (
          <span className="ml-auto text-xs text-muted-foreground">
            {formatBytes(model.size)}
          </span>
        ) : null}
      </div>

      {pulling ? (
        <div className="mt-3 space-y-1">
          <Progress value={progress ?? 8} className="h-1.5" />
          <p className="truncate text-xs text-accent">
            {pulling.status}
            {progress !== undefined ? ` ${progress}%` : ""}
          </p>
        </div>
      ) : null}

      <div className="mt-3 grid grid-cols-3 gap-2">
        <Button
          variant={selected ? "default" : "outline"}
          size="sm"
          className="rounded-md"
          onClick={onUse}
        >
          Use
        </Button>
        <Button
          variant="outline"
          size="sm"
          className="rounded-md"
          onClick={onPull}
          disabled={Boolean(pulling)}
        >
          <Download className="h-3.5 w-3.5" />
        </Button>
        <Button
          variant="outline"
          size="sm"
          className="rounded-md"
          onClick={onDelete}
          disabled={!model.installed || Boolean(pulling)}
        >
          <Trash2 className="h-3.5 w-3.5" />
        </Button>
      </div>
    </div>
  );
}

function ChatBubble({ line }: { line: ChatLine }) {
  return (
    <div
      className={cn(
        "whitespace-pre-wrap break-words rounded-md border px-3 py-2",
        line.role === "user" && "border-primary/40 bg-primary/10 text-cyan-100",
        line.role === "agent" && "border-border bg-background/40",
        line.role === "meta" && "border-transparent bg-transparent px-0 py-0 text-muted-foreground",
        line.role === "error" && "border-destructive/40 bg-destructive/10 text-rose-100",
      )}
    >
      {line.role === "user" ? "▶ " : null}
      {line.text}
    </div>
  );
}
