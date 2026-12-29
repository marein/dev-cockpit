# ACP stdio JSON RPC handler for tests/e2e/fakes/agy.
import json
import os
import sys
import time

from instance import same_instance


def acp_servers(script_path):
    me = os.path.realpath(script_path)
    count = 0
    for pid in os.listdir("/proc"):
        try:
            with open("/proc/%s/cmdline" % pid, "rb") as f:
                argv = [a.decode() for a in f.read().split(b"\0") if a]
            if "acp" in argv and any(os.path.realpath(a) == me for a in argv if a.endswith("agy")) and same_instance(pid):
                count += 1
        except (OSError, ValueError):
            continue
    return count


def serve(args, root, models, database, conversation_cls, emit, note_argv, restart_server):
    if "--help" in args or "-h" in args:
        print("Usage: agy acp [flags]\n  --dangerously-skip-permissions")
        return 0
    note_argv(["acp"] + args)
    slugs = [slug for slug, _ in models]
    conversation, model = None, ""

    def reply(req_id, res):
        emit({"jsonrpc": "2.0", "id": req_id, "result": res})

    def err(req_id, code, message):
        emit({"jsonrpc": "2.0", "id": req_id, "error": {"code": code, "message": message}})

    try:
        for line in sys.stdin:
            try:
                msg = json.loads(line)
            except ValueError:
                continue
            if "id" not in msg:
                continue
            req_id, method, params = msg["id"], msg.get("method"), msg.get("params") or {}
            if method == "initialize":
                reply(req_id, {"protocolVersion": 1})
            elif method == "session/load":
                sid = params.get("sessionId", "")
                if os.path.exists(os.path.join(root, "fake-signed-out")):
                    err(req_id, -32000, "Authentication required")
                elif not os.path.exists(database(sid)):
                    err(req_id, -32002, "Session not found: %s" % sid)
                else:
                    conversation = conversation_cls(params.get("cwd") or os.getcwd(), "", "")
                    conversation.open(sid)
                    reply(req_id, {"sessionId": sid})
                    emit({"jsonrpc": "2.0", "method": "session/update", "params": {"sessionId": sid, "update": {
                        "sessionUpdate": "available_commands_update",
                        "availableCommands": [{"name": "goal", "description": "Goal"}, {"name": "compact", "description": "Compact"}],
                    }}})
            elif method == "session/set_model":
                mid = params.get("modelId", "")
                if mid not in slugs:
                    err(req_id, -32602, "Unknown model ID: %s" % mid)
                else:
                    model = mid
                    reply(req_id, {})
            elif method == "session/prompt":
                text = "".join(p.get("text", "") for p in (params.get("prompt") or []) if isinstance(p, dict) and p.get("type") == "text")
                if not conversation or params.get("sessionId") != conversation.id or text != "/compact":
                    err(req_id, -32602, "unexpected prompt")
                    continue
                asked = [content for kind, content in conversation.history() if kind == "USER_INPUT"]
                last = asked[-1] if asked else ""
                if "COMPACT_LONG" in last:
                    time.sleep(6)
                elif "COMPACT_RESTART" in last:
                    time.sleep(1.5)
                    restart_server()
                    time.sleep(3)
                if "COMPACT_REFUSE" in last:
                    err(req_id, -32000, "Compaction failed: the summary was too long.")
                    continue
                conversation.step("SYSTEM_MESSAGE", "")
                conversation.step("CHECKPOINT", "# Resuming from a compaction")
                with open(os.path.join(root, "fake-compactions"), "a") as f:
                    f.write("%s %s\n" % (conversation.id, model or "default"))
                reply(req_id, {"stopReason": "end_turn"})
            else:
                err(req_id, -32601, "method not found")
    finally:
        if conversation and conversation.presence:
            conversation.presence.close()
    return 0
