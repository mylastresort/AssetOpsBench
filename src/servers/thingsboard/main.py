"""
AssetOpsBench → ThingsBoard MCP Proxy
======================================
Bridges the AssetOpsBench stdio agent framework to a remote
ThingsBoard MCP server running over HTTP/SSE.

Flow:
  AssetOpsBench agent (stdio)
      └─► this proxy
              └─► ThingsBoard MCP server (HTTP/SSE :8201)

Environment variables:
  TB_MCP_SSE_URL          ThingsBoard MCP SSE endpoint
                          default: http://localhost:8201/sse
  TB_MCP_RECONNECT_TRIES  Max connection attempts  (default: 5)
  TB_MCP_RECONNECT_DELAY  Initial backoff seconds  (default: 2.0)

Usage:
  python tb_mcp_proxy.py
"""

import asyncio
import json
import logging
import os
import sys
from contextlib import asynccontextmanager

import mcp.server.stdio
import mcp.types as types
from mcp import ClientSession
from mcp.client.sse import sse_client
from mcp.server import NotificationOptions, Server
from mcp.server.models import InitializationOptions

# ── Configuration ──────────────────────────────────────────────────────────────

TB_MCP_SSE_URL: str = os.getenv("TB_MCP_SSE_URL", "http://localhost:8201/sse")
RECONNECT_TRIES: int = int(os.getenv("TB_MCP_RECONNECT_TRIES", "5"))
RECONNECT_DELAY: float = float(os.getenv("TB_MCP_RECONNECT_DELAY", "2.0"))

# ── Logging ────────────────────────────────────────────────────────────────────

logging.basicConfig(
    level=getattr(logging, os.environ.get("LOG_LEVEL", "WARNING").upper(), logging.WARNING),
    format="%(asctime)s [%(levelname)s] %(name)s: %(message)s",
    stream=sys.stderr,
)
log = logging.getLogger("assetopsbench.tb-proxy")

# ── Proxy server ───────────────────────────────────────────────────────────────

proxy = Server("assetopsbench-thingsboard-proxy")

# Set once the ThingsBoard MCP session is established.
_tb_session: ClientSession | None = None


_LOCAL_TOOLS = [
    types.Tool(
        name="thingsboard_list_devices",
        description=(
            "List ThingsBoard tenant devices with names, ids, types, and labels. "
            "Use this for broad questions like what devices or sensors are "
            "available. In many ThingsBoard setups, sensors are modeled as "
            "devices."
        ),
        inputSchema={
            "type": "object",
            "properties": {
                "pageSize": {
                    "type": "string",
                    "description": "Maximum devices to return. Default: 100.",
                },
                "page": {
                    "type": "string",
                    "description": "Zero-based result page. Default: 0.",
                },
                "type": {
                    "type": "string",
                    "description": "Optional ThingsBoard device type filter.",
                },
                "textSearch": {
                    "type": "string",
                    "description": "Optional name/label search text.",
                },
            },
            "required": [],
        },
    ),
    types.Tool(
        name="thingsboard_list_sensors",
        description=(
            "List available ThingsBoard sensors by listing tenant devices. "
            "Use this when the user asks which sensors are available."
        ),
        inputSchema={
            "type": "object",
            "properties": {
                "pageSize": {
                    "type": "string",
                    "description": "Maximum sensors/devices to return. Default: 100.",
                },
                "page": {
                    "type": "string",
                    "description": "Zero-based result page. Default: 0.",
                },
                "type": {
                    "type": "string",
                    "description": "Optional ThingsBoard device type filter.",
                },
                "textSearch": {
                    "type": "string",
                    "description": "Optional name/label search text.",
                },
            },
            "required": [],
        },
    ),
]


def _session() -> ClientSession:
    if _tb_session is None:
        raise RuntimeError("ThingsBoard MCP session is not initialised yet.")
    return _tb_session


# ── Tool passthrough ───────────────────────────────────────────────────────────
# AssetOpsBench agents (IoT, FMSR, TSFM, WO) discover and call tools via these
# two handlers.  All tool definitions and results are forwarded transparently.

@proxy.list_tools()
async def list_tools() -> list[types.Tool]:
    result = await _session().list_tools()
    log.debug("list_tools → %d tools advertised by ThingsBoard MCP", len(result.tools))
    return [*_LOCAL_TOOLS, *result.tools]


@proxy.call_tool()
async def call_tool(
    name: str,
    arguments: dict | None,
) -> list[types.TextContent | types.ImageContent | types.EmbeddedResource]:
    """
    Forward a tool call from an AssetOpsBench agent (e.g. IoTAgent calling
    'history' or FMSRAgent calling 'get_failure_mode') to ThingsBoard MCP.
    """
    cleaned_arguments = _normalize_arguments(arguments or {})
    log.info("→ call_tool '%s'  args=%s", name, cleaned_arguments)
    try:
        if name in {"thingsboard_list_devices", "thingsboard_list_sensors"}:
            return await _list_devices(cleaned_arguments)
        result = await _session().call_tool(name, cleaned_arguments)
        log.info("← call_tool '%s' OK  blocks=%d", name, len(result.content))
        return result.content
    except Exception as exc:
        log.error("call_tool '%s' failed: %s", name, exc)
        # Return a well-formed error block so the ReAct loop can recover
        # rather than crashing the agent trajectory.
        return [
            types.TextContent(
                type="text",
                text=f"[ThingsBoard MCP error calling '{name}'] {exc}",
            )
        ]


def _normalize_arguments(arguments: dict) -> dict:
    cleaned: dict = {}
    for key, value in arguments.items():
        if value is None:
            continue
        item = _normalize_argument_value(value)
        if key.endswith("Json") and isinstance(item, (dict, list)):
            item = json.dumps(item)
        cleaned[key] = item
    return cleaned


def _normalize_argument_value(value):
    if isinstance(value, dict):
        return {
            key: _normalize_argument_value(item)
            for key, item in value.items()
            if item is not None
        }
    if isinstance(value, list):
        return [_normalize_argument_value(item) for item in value if item is not None]
    return value


async def _list_devices(
    arguments: dict,
) -> list[types.TextContent | types.ImageContent | types.EmbeddedResource]:
    remote_args = {
        "pageSize": str(arguments.get("pageSize") or "100"),
        "page": str(arguments.get("page") or "0"),
    }
    for key in ("type", "textSearch"):
        if arguments.get(key):
            remote_args[key] = str(arguments[key])

    result = await _session().call_tool("getTenantDevices", remote_args)
    return _summarize_devices(result.content)


def _summarize_devices(
    content: list[types.TextContent | types.ImageContent | types.EmbeddedResource],
) -> list[types.TextContent | types.ImageContent | types.EmbeddedResource]:
    raw_text = "\n".join(
        item.text for item in content if isinstance(item, types.TextContent)
    )
    try:
        payload = json.loads(raw_text)
    except json.JSONDecodeError:
        return content

    rows = payload.get("data", []) if isinstance(payload, dict) else []
    devices = []
    for row in rows:
        if not isinstance(row, dict):
            continue
        entity_id = row.get("id") if isinstance(row.get("id"), dict) else {}
        devices.append(
            {
                "id": entity_id.get("id"),
                "name": row.get("name"),
                "type": row.get("type"),
                "label": row.get("label"),
            }
        )

    device_names = [device["name"] for device in devices if device.get("name")]
    device_types = sorted(
        {device["type"] for device in devices if device.get("type")}
    )
    devices_by_type = {
        device_type: [
            device["name"]
            for device in devices
            if device.get("type") == device_type and device.get("name")
        ]
        for device_type in device_types
    }
    summary = {
        "total_devices": payload.get("totalElements", len(devices)),
        "returned_devices": len(devices),
        "has_next": payload.get("hasNext", False),
        "message": (
            f"Found {payload.get('totalElements', len(devices))} ThingsBoard "
            f"sensor/device records across {len(device_types)} device types."
        ),
        "device_types": device_types,
        "device_names": device_names,
        "devices_by_type": devices_by_type,
        "devices": devices,
    }
    return [types.TextContent(type="text", text=json.dumps(summary, indent=2))]


# ── Resource passthrough ───────────────────────────────────────────────────────

@proxy.list_resources()
async def list_resources() -> list[types.Resource]:
    result = await _session().list_resources()
    return result.resources


@proxy.read_resource()
async def read_resource(uri: str) -> str | bytes:
    result = await _session().read_resource(uri)
    for block in result.contents:
        if hasattr(block, "text"):
            return block.text
        if hasattr(block, "blob"):
            return block.blob
    return ""


# ── Prompt passthrough ─────────────────────────────────────────────────────────

@proxy.list_prompts()
async def list_prompts() -> list[types.Prompt]:
    result = await _session().list_prompts()
    return result.prompts


@proxy.get_prompt()
async def get_prompt(
    name: str, arguments: dict[str, str] | None
) -> types.GetPromptResult:
    return await _session().get_prompt(name, arguments or {})


# ── Resilient connection to ThingsBoard MCP ────────────────────────────────────

@asynccontextmanager
async def thingsboard_session():
    """
    Open an SSE connection to ThingsBoard MCP with exponential-backoff retry.
    Yields the initialised ClientSession.
    """
    global _tb_session

    delay = RECONNECT_DELAY
    last_exc: Exception | None = None

    for attempt in range(1, RECONNECT_TRIES + 1):
        try:
            log.info(
                "Connecting to ThingsBoard MCP %s  (attempt %d/%d)",
                TB_MCP_SSE_URL, attempt, RECONNECT_TRIES,
            )
            async with sse_client(url=TB_MCP_SSE_URL) as (read, write):
                async with ClientSession(read, write) as session:
                    await session.initialize()
                    _tb_session = session
                    log.info("ThingsBoard MCP session ready.")
                    yield session
                    return  # clean exit — don't retry

        except Exception as exc:
            last_exc = exc
            _tb_session = None
            log.warning("Attempt %d/%d failed: %s", attempt, RECONNECT_TRIES, exc)
            if attempt < RECONNECT_TRIES:
                log.info("Retrying in %.1fs …", delay)
                await asyncio.sleep(delay)
                delay = min(delay * 2, 30.0)

    raise RuntimeError(
        f"Could not reach ThingsBoard MCP at {TB_MCP_SSE_URL} "
        f"after {RECONNECT_TRIES} attempts. Last error: {last_exc}"
    )


# ── Entry point ────────────────────────────────────────────────────────────────

async def _main_async() -> None:
    async with thingsboard_session():
        init_opts = InitializationOptions(
            server_name="assetopsbench-thingsboard-proxy",
            server_version="1.0.0",
            capabilities=proxy.get_capabilities(
                notification_options=NotificationOptions(),
                experimental_capabilities={},
            ),
        )

        log.info(
            "Proxy active — forwarding AssetOpsBench stdio ↔ ThingsBoard MCP SSE"
        )
        async with mcp.server.stdio.stdio_server() as (srv_read, srv_write):
            await proxy.run(srv_read, srv_write, init_opts)


def main() -> None:
    asyncio.run(_main_async())


if __name__ == "__main__":
    main()
