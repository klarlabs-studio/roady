#!/usr/bin/env python3
"""Minimal stdio MCP client for the verified-intent fixtures.

Starts `<roady> mcp` in a project directory, runs a list of tool calls and
prints one JSON line per call: {"tool", "args", "is_error", "text",
"elapsed_s", "elicitations"}. Standard library only, so a fixture needs
nothing installed beyond the binary under test.

Usage:
  mcp_client.py --cwd DIR [--roady BIN] [--elicitation MODE] -

The calls are read from stdin only: a JSON array of
{"tool": name, "args": {...}}. No file path is accepted, so nothing from
the command line is opened. MODE says how the client answers the server's elicitation/create
requests (the user's confirmation of a gated decision):

  none     the client does not declare elicitation support (default)
  accept   declares it and answers {"approve": true}
  decline  declares it and answers with action "decline"
  ignore   declares it and never answers (a client that shows nothing)
"""
import argparse
import json
import subprocess
import sys
import time

PROTOCOL = "2025-06-18"


class Client:
    def __init__(self, roady, cwd, elicitation):
        self.elicitation = elicitation
        self.next_id = 0
        self.proc = subprocess.Popen(
            [roady, "mcp"], cwd=cwd, stdin=subprocess.PIPE,
            stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
        caps = {} if elicitation == "none" else {"elicitation": {}}
        init = self.request("initialize", {
            "protocolVersion": PROTOCOL, "capabilities": caps,
            "clientInfo": {"name": "verified-intent-fixtures", "version": "0"}})
        self.server_info = init.get("result", {}).get("serverInfo", {})
        self.notify("notifications/initialized", {})

    def send(self, msg):
        self.proc.stdin.write(json.dumps(msg) + "\n")
        self.proc.stdin.flush()

    def notify(self, method, params):
        self.send({"jsonrpc": "2.0", "method": method, "params": params})

    def request(self, method, params, seen=None):
        self.next_id += 1
        rid = self.next_id
        self.send({"jsonrpc": "2.0", "id": rid, "method": method, "params": params})
        while True:
            line = self.proc.stdout.readline()
            if not line:
                raise RuntimeError("server closed stdout")
            try:
                msg = json.loads(line)
            except json.JSONDecodeError:
                continue
            if msg.get("method") == "elicitation/create" and "id" in msg:
                if seen is not None:
                    seen.append(msg.get("params", {}).get("message", ""))
                self.answer_elicitation(msg["id"])
                continue
            if msg.get("id") == rid and "method" not in msg:
                return msg

    def answer_elicitation(self, rid):
        if self.elicitation == "accept":
            result = {"action": "accept", "content": {"approve": True}}
        elif self.elicitation == "decline":
            result = {"action": "decline"}
        else:  # ignore: never answer
            return
        self.send({"jsonrpc": "2.0", "id": rid, "result": result})

    def call(self, tool, args):
        seen = []
        start = time.monotonic()
        resp = self.request("tools/call", {"name": tool, "arguments": args}, seen)
        elapsed = round(time.monotonic() - start, 2)
        if "error" in resp:
            return {"tool": tool, "args": args, "is_error": True,
                    "text": json.dumps(resp["error"]), "elapsed_s": elapsed,
                    "elicitations": seen}
        res = resp.get("result", {})
        text = "\n".join(c.get("text", "") for c in res.get("content", [])
                         if c.get("type") == "text")
        return {"tool": tool, "args": args, "is_error": bool(res.get("isError")),
                "text": text, "elapsed_s": elapsed, "elicitations": seen}

    def close(self):
        try:
            self.proc.stdin.close()
            self.proc.wait(timeout=10)
        except Exception:
            self.proc.kill()


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--cwd", required=True)
    ap.add_argument("--roady", default="roady")
    ap.add_argument("--elicitation", default="none",
                    choices=["none", "accept", "decline", "ignore"])
    ap.add_argument("--server-info", action="store_true",
                    help="print the server's serverInfo first")
    ap.add_argument("calls", choices=["-"],
                    help='"-": read the JSON array of calls from stdin')
    a = ap.parse_args()
    calls = json.load(sys.stdin)
    c = Client(a.roady, a.cwd, a.elicitation)
    try:
        if a.server_info:
            print(json.dumps({"server_info": c.server_info}))
        for call in calls:
            print(json.dumps(c.call(call["tool"], call.get("args", {}))), flush=True)
    finally:
        c.close()


if __name__ == "__main__":
    main()
