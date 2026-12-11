// OpenClaw plugin: the agent's side of agentenv.
// - five tools that call the agentenv command with the agent as writer (restore is subject to an approval policy)
// - a guard on the shell tool that notices installs going around the declaration
// - a short instruction telling the agent the tools exist
import { execFile } from "node:child_process";
import { appendFileSync, mkdirSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";
import { Type } from "typebox";
import { definePluginEntry } from "openclaw/plugin-sdk/plugin-entry";

const BIN = process.env.AGENTENV_BIN ?? "agentenv";
const HOME = process.env.AGENTENV_HOME ?? join(homedir(), ".agentenv");
// block: stop install commands and point to software_add (the agent can still insist with AGENTENV_BYPASS=1)
// observe: let them run, only record them      off: do nothing
const GUARD = process.env.AGENTENV_GUARD ?? "block";
// AGENTENV_TOOLS=off registers no tools and no instruction: the plugin then only records shell commands.
// That is the instrumented baseline for experiments.
const TOOLS = (process.env.AGENTENV_TOOLS ?? "on") !== "off";
const LOG = join(HOME, "guard.jsonl");

// Commands that install software for the whole machine.
const INSTALL: RegExp[] = [
  /\b(brew|apt|apt-get|dnf|yum|zypper)\s+(-\S+\s+)*install\b/,
  /\bapk\s+(-\S+\s+)*add\b/,
  /\bpacman\s+-S/,
  /\bnpm\s+(i|install|add)\b[^|;&]*\s(-g|--global)\b/,
  /\bnpm\s+(-g|--global)\s+(i|install|add)\b/,
  /\b(pnpm|yarn)\s+(global\s+add|add\s+(-g|--global))\b/,
  /\b(pipx|gem)\s+install\b/,
  /\buv\s+tool\s+install\b/,
  /\bcargo\s+(b?install)\b/,
  /\bgo\s+install\b/,
  /\bnix\s+profile\s+(install|add)\b/,
  /\bnix-env\s+(-i|--install)/,
  /\b(curl|wget)\b[^|]*\|\s*(sudo\s+)?(ba|z)?sh\b/,
];
// Commands that use a tool once without installing it. They change nothing on the machine, so they are
// not installs: recorded as one-offs, never blocked.
const ONE_OFF: RegExp[] = [
  /\bnix\s+(run|shell)\b/,
  /\bnix-shell\s+(-p|--packages)\b/,
  /\b(npx|bunx|uvx)\s/,
  /\b(pnpm|yarn)\s+dlx\b/,
  /\bpipx\s+run\b/,
  /\bdocker\s+run\b/,
];
// Commands that may or may not be machine-wide (pip inside a project environment is fine). Recorded, never blocked.
const MAYBE: RegExp[] = [/\bpip3?\s+install\b/, /\bpython3?\s+-m\s+pip\s+install\b/];

function record(entry: Record<string, unknown>) {
  try {
    mkdirSync(HOME, { recursive: true });
    appendFileSync(LOG, JSON.stringify({ time: new Date().toISOString(), ...entry }) + "\n");
  } catch {
    // the guard must never break a tool call
  }
}

function agentenv(args: string[]) {
  return new Promise<{ content: { type: "text"; text: string }[]; details: { ok: boolean } }>((resolve) => {
    execFile(
      BIN,
      args,
      { env: { ...process.env, AGENTENV_WRITER: "agent" }, timeout: 600_000, maxBuffer: 1 << 20 },
      (err, stdout, stderr) => {
        const text = `${stdout}${stderr}`.trim() || (err ? String(err) : "done");
        record({ kind: "tool", args, ok: !err, reply: text.slice(0, err ? 600 : 160) });
        resolve({ content: [{ type: "text", text: err ? `FAILED: ${text}` : text }], details: { ok: !err } });
      },
    );
  });
}

// This machine, in the words release pages use (linux/darwin, arm64/aarch64, x64/amd64).
const MACHINE = `${process.platform} ${process.arch === "arm64" ? "arm64 (aarch64)" : process.arch === "x64" ? "x64 (amd64, x86_64)" : process.arch}`;

export default definePluginEntry({
  id: "agentenv",
  name: "Declared software",
  description: "Install and remove software through one recorded declaration.",
  register(api) {
    api.on("before_tool_call", async (event) => {
      if (GUARD === "off" || event.toolName !== "exec") return;
      // In Code Mode the model writes a script that calls exec(); that outer script shares the name "exec".
      // Only the real shell commands inside it are checked, otherwise a search for "apt install" gets blocked.
      if (event.toolKind === "code_mode_exec") return;
      const command = typeof event.params?.command === "string" ? event.params.command : "";
      record({ kind: "exec", command: command.slice(0, 600) });
      if (ONE_OFF.some((r) => r.test(command))) record({ kind: "one-off", command: command.slice(0, 600) });
      const certain = INSTALL.some((r) => r.test(command));
      if (!certain && !MAYBE.some((r) => r.test(command))) return;
      if (!certain) return void record({ kind: "shell-install", action: "observed-maybe", command });
      if (/\bAGENTENV_BYPASS=1\b/.test(command)) return void record({ kind: "shell-install", action: "bypassed", command });
      if (GUARD !== "block") return void record({ kind: "shell-install", action: "observed", command });
      record({ kind: "shell-install", action: "blocked", command });
      return {
        block: true,
        blockReason:
          "This command installs software outside the declaration, so it would not be recorded or survive a redeployment. " +
          "Use software_add instead (a package name, or a name plus the public download url of a release). " +
          "If software_add cannot provide it, run the command again with AGENTENV_BYPASS=1 in front; it will be recorded as undeclared.",
      };
    });
    if (!TOOLS) return;

    api.registerTool({
      name: "software_add",
      description:
        "Install a command-line tool on this machine: usable at once, recorded, and still there after the machine is rebuilt. " +
        "Use it instead of apt, brew, npm -g, pipx, cargo install, go install or curl | sh. " +
        "Give only `name` to install that package from the package index; if the name is unknown the reply lists the closest names, so just try. " +
        "Give `url` as well to install one exact release: the public download URL of the ready-built binary (or of a .tar.gz/.tar.xz/.zip that contains a file called `name`) " +
        `for this machine (${MACHINE}), for example a GitHub release asset. It is pinned by hash. Use this when a specific version is required. ` +
        "Calling it again for the same name with a url replaces the entry. Not for libraries or source repositories: those go in the project.",
      parameters: Type.Object({
        name: Type.String({ description: "The command to install, e.g. jq. For an index package this is the package name (sometimes different from apt, e.g. poppler-utils, p7zip)." }),
        url: Type.Optional(Type.String({ description: "Public https download URL of the ready-built file. It must be reachable from other machines, so never a local address." })),
      }),
      async execute(_id, p) {
        return agentenv(p.url ? ["add", p.name, "--url", p.url] : ["add", p.name]);
      },
    });

    api.registerTool({
      name: "software_remove",
      description: "Uninstall a tool that was installed with software_add.",
      parameters: Type.Object({ name: Type.String({ description: "The name it was installed under." }) }),
      async execute(_id, p) {
        return agentenv(["remove", p.name]);
      },
    });

    api.registerTool({
      name: "software_search",
      description: "Find which package provides a command, e.g. 7z or pdftotext. Only needed when software_add did not recognise a name and its suggestions did not help.",
      parameters: Type.Object({ words: Type.String({ description: "One or more command or package names, separated by spaces." }) }),
      async execute(_id, p) {
        return agentenv(["search", ...p.words.split(/\s+/).filter(Boolean)]);
      },
    });

    api.registerTool({
      name: "software_status",
      description: "List what was installed with software_add, with sources and the history of changes. Not needed before installing or using a tool.",
      parameters: Type.Object({}),
      async execute() {
        const st = await agentenv(["status"]);
        const h = await agentenv(["history"]);
        return { content: [{ type: "text", text: `${st.content[0].text}\n\nhistory:\n${h.content[0].text}` }], details: { ok: st.details.ok } };
      },
    });

    api.registerTool({
      name: "software_restore",
      description:
        "When the person asks to go back to an earlier state of the installed software (e.g. 'it worked on Monday'): files a request to put the software back exactly as it was at that version. " +
        "It is NOT applied by this call: a person has to approve it, so afterwards tell them the request id and what it would change, and stop there. " +
        "Do not reach the same state another way (for example by removing tools one by one) while the request is waiting. " +
        "Call software_status first: its history lists the versions with dates. Only on the person's request.",
      parameters: Type.Object({ version: Type.String({ description: "The version id from the history shown by software_status, e.g. 4222b5d." }) }),
      async execute(_id, p) {
        return agentenv(["restore", p.version]);
      },
    });

    api.on("before_prompt_build", () => ({
      appendSystemContext:
        "Installing software on this machine goes through the software_add tool. Do not use apt, brew, npm -g, pipx, cargo install, go install or curl | sh: " +
        "those installs are not recorded and are lost when the machine is rebuilt.\n" +
        "- software_add({name}) installs a command by package name. If the name is wrong, the reply lists the right ones, so just try it.\n" +
        `- software_add({name, url}) installs one exact release from its public download URL (e.g. a GitHub release asset for this machine: ${MACHINE}). Use it when a specific version is required.\n` +
        "- software_remove({name}) uninstalls. software_search({words}) and software_status({}) are rarely needed.\n" +
        "- If the person asks to go back to an earlier state of the software: software_status({}) shows the versions, software_restore({version}) files a request that a person must approve.\n" +
        "If a reply says a request is waiting for a person's approval, nothing was changed: tell the person the request id and stop; do not get the same result another way.\n" +
        "Tools installed this way are on the PATH in every session, also after a rebuild; do not check for them first, just run them. " +
        "Libraries and source repositories are not installed this way: keep them in the project (python3 -m venv, npm install, git clone).",
    }));
  },
});
