---
title: Installing & Using the Oops AI Skill
status: active
tags: [ai, skill, agents, oops, oopsbox, onboarding]
synapses: ["README.md", "docs/howto/README.md", "docs/specs/remote.md", "docs/specs/cli.md"]
---

# Installing & Using the Oops AI Skill [การติดตั้งและใช้งานสกิล Oops สำหรับ AI]

- **Parent Guides**: [README.md](../../README.md), [docs/howto/README.md](README.md)
- **Skill Source**: [skills/oops/SKILL.md](../../skills/oops/SKILL.md)

This guide covers installing, updating, and referencing the `oops` AI skill globally so AI coding agents recognize `oops`, `oopsbox`, `<service>.oops` DNS, `oops push`, `oops deploy`, `oops rx`, and `oops tunnel` in every new project repository.

---

## Global Installation & Update [การติดตั้งและอัปเดตระดับเครื่อง]

Choose one installation method depending on whether the `oops` repository is cloned locally on your workstation.

### Option A — Local Symlink (Recommended when `oops` Repo is Cloned) [เชื่อม Symlink อัปเดตอัตโนมัติตาม Git]

Linking directly to `skills/oops` keeps the global AI skill synchronized automatically every time you pull or update the `oops` repository:

```bash
# Replace /path/to/oops with your local oops repository directory
OOPS_REPO="/path/to/oops"

# Antigravity global skills directory
mkdir -p ~/.gemini/config/skills
ln -sfn "${OOPS_REPO}/skills/oops" ~/.gemini/config/skills/oops

# Alternative: cross-agent global skills directory (use instead of ~/.gemini/config/skills if your client scans both)
# mkdir -p ~/.agents/skills && ln -sfn "${OOPS_REPO}/skills/oops" ~/.agents/skills/oops
```

To update later, run `git pull` inside the `oops` repository. No extra skill sync command is required.

### Option B — Standalone Download & Update (No Local Repo Clone) [ดาวน์โหลดหรืออัปเดตตรงจาก GitHub]

On workstations that only install the `oops` binary without cloning the repository, install or update `SKILL.md` directly from GitHub:

```bash
mkdir -p ~/.gemini/config/skills/oops && \
  curl -fsSL https://raw.githubusercontent.com/noyzilla/oops/main/skills/oops/SKILL.md \
  -o ~/.gemini/config/skills/oops/SKILL.md
```

Re-run the exact same command whenever you update `oops` (`oops selfupdate`) to fetch the latest skill instructions.

---

## Referencing `oops` in New Application Projects [การตั้งค่าในโปรเจกต์ใหม่เพื่อให้ AI รู้จัก Oops]

Once the `oops` skill is installed globally, AI agents discover its metadata automatically. To guarantee the agent activates the skill even when prompts do not mention `oops` by name (for example, "set up Postgres and deploy this app"), add this concise block to the new project's `AGENTS.md`:

```markdown
## Infrastructure & Deployment (`oops` & `oopsbox`)
- Local services, DNS (`<service>.oops`, `https://*.web.oops`), and shared databases run on `oopsbox` (`~/oopsbox`). Do not create duplicate local DB/proxy containers.
- Remote delivery uses `oops push <image> @<remote>`, `oops deploy /<stack> @<remote>`, `oops rx @<remote> up /<stack>`, and `oops tunnel @<remote>`. Load the `oops` skill before editing Compose files, `.env`, or deploy scripts.
```

---

## Verification [การตรวจสอบหลังติดตั้ง]

Verify that `SKILL.md` is readable in your global skills directory:

```bash
head -n 10 ~/.gemini/config/skills/oops/SKILL.md
```

Expected output displays the YAML frontmatter starting with `name: oops`. Start a new AI session in any project workspace and ask how to deploy or connect to `postgres.oops` to confirm automatic skill activation.
