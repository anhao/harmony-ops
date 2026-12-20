// Copyright 2026 anhao <im@alone88.cn>
// SPDX-License-Identifier: Apache-2.0

package skill

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// AgentSpec describes where a supported AI agent discovers global and project skills.
// Paths use "/" separators and leading "~/" for the user's home directory.
type AgentSpec struct {
	Name             string   `json:"name"`
	DisplayName      string   `json:"display_name"`
	ProjectSkillsDir string   `json:"project_skills_dir"`
	GlobalSkillsDir  string   `json:"global_skills_dir"`
	DetectDirs       []string `json:"-"`
}

// SupportedAgents mirrors the multi-agent registry used across HarmonyOS tooling
// (devecocli / Agent Skills standard), covering both international and domestic agents.
var SupportedAgents = []AgentSpec{
	{Name: "amp", DisplayName: "Amp", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.config/agents/skills", DetectDirs: []string{"~/.config/amp"}},
	{Name: "antigravity", DisplayName: "Antigravity", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.gemini/antigravity/skills", DetectDirs: []string{"~/.gemini/antigravity"}},
	{Name: "antigravity-cli", DisplayName: "Antigravity CLI", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.gemini/antigravity-cli/skills", DetectDirs: []string{"~/.gemini/antigravity-cli"}},
	{Name: "astrbot", DisplayName: "AstrBot", ProjectSkillsDir: "data/skills", GlobalSkillsDir: "~/.astrbot/data/skills", DetectDirs: []string{"~/.astrbot"}},
	{Name: "atomcode", DisplayName: "AtomCode", ProjectSkillsDir: ".atomcode/skills", GlobalSkillsDir: "~/.atomcode/skills", DetectDirs: []string{"~/.atomcode"}},
	{Name: "augment", DisplayName: "Augment", ProjectSkillsDir: ".augment/skills", GlobalSkillsDir: "~/.augment/skills", DetectDirs: []string{"~/.augment"}},
	{Name: "bob", DisplayName: "IBM Bob", ProjectSkillsDir: ".bob/skills", GlobalSkillsDir: "~/.bob/skills", DetectDirs: []string{"~/.bob"}},
	{Name: "claude-code", DisplayName: "Claude Code", ProjectSkillsDir: ".claude/skills", GlobalSkillsDir: "~/.claude/skills", DetectDirs: []string{"~/.claude"}},
	{Name: "cline", DisplayName: "Cline", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.agents/skills", DetectDirs: []string{"~/.cline"}},
	{Name: "codearts-agent", DisplayName: "CodeArts Agent", ProjectSkillsDir: ".codeartsdoer/skills", GlobalSkillsDir: "~/.codeartsdoer/skills", DetectDirs: []string{"~/.codeartsdoer"}},
	{Name: "codebuddy", DisplayName: "CodeBuddy", ProjectSkillsDir: ".codebuddy/skills", GlobalSkillsDir: "~/.codebuddy/skills", DetectDirs: []string{"~/.codebuddy"}},
	{Name: "codex", DisplayName: "Codex", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.agents/skills", DetectDirs: []string{"~/.codex", "~/.agents"}},
	{Name: "continue", DisplayName: "Continue", ProjectSkillsDir: ".continue/skills", GlobalSkillsDir: "~/.continue/skills", DetectDirs: []string{"~/.continue"}},
	{Name: "crush", DisplayName: "Crush", ProjectSkillsDir: ".crush/skills", GlobalSkillsDir: "~/.config/crush/skills", DetectDirs: []string{"~/.config/crush"}},
	{Name: "cursor", DisplayName: "Cursor", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.cursor/skills", DetectDirs: []string{"~/.cursor"}},
	{Name: "deepagents", DisplayName: "Deep Agents", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.deepagents/agent/skills", DetectDirs: []string{"~/.deepagents"}},
	{Name: "deveco", DisplayName: "DevEco", ProjectSkillsDir: ".deveco/skills", GlobalSkillsDir: "~/.config/deveco/skills", DetectDirs: []string{"~/.config/deveco"}},
	{Name: "devin", DisplayName: "Devin for Terminal", ProjectSkillsDir: ".devin/skills", GlobalSkillsDir: "~/.config/devin/skills", DetectDirs: []string{"~/.config/devin"}},
	{Name: "droid", DisplayName: "Droid", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.factory/skills", DetectDirs: []string{"~/.factory"}},
	{Name: "dsh", DisplayName: "DeepSeek Harness", ProjectSkillsDir: ".dsh/skills", GlobalSkillsDir: "~/.dsh/skills", DetectDirs: []string{"~/.dsh"}},
	{Name: "gemini-cli", DisplayName: "Gemini CLI", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.gemini/skills", DetectDirs: []string{"~/.gemini/skills"}},
	{Name: "github-copilot", DisplayName: "GitHub Copilot", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.copilot/skills", DetectDirs: []string{"~/.copilot"}},
	{Name: "goose", DisplayName: "Goose", ProjectSkillsDir: ".goose/skills", GlobalSkillsDir: "~/.config/goose/skills", DetectDirs: []string{"~/.config/goose"}},
	{Name: "grok", DisplayName: "Grok Build", ProjectSkillsDir: ".grok/skills", GlobalSkillsDir: "~/.grok/skills", DetectDirs: []string{"~/.grok"}},
	{Name: "hermes-agent", DisplayName: "Hermes Agent", ProjectSkillsDir: ".hermes/skills", GlobalSkillsDir: "~/.hermes/skills", DetectDirs: []string{"~/.hermes"}},
	{Name: "iflow-cli", DisplayName: "iFlow CLI", ProjectSkillsDir: ".iflow/skills", GlobalSkillsDir: "~/.iflow/skills", DetectDirs: []string{"~/.iflow"}},
	{Name: "junie", DisplayName: "Junie", ProjectSkillsDir: ".junie/skills", GlobalSkillsDir: "~/.junie/skills", DetectDirs: []string{"~/.junie"}},
	{Name: "kilo", DisplayName: "Kilo Code", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.kilo/skills", DetectDirs: []string{"~/.kilo"}},
	{Name: "kimi-code-cli", DisplayName: "Kimi Code CLI", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.agents/skills", DetectDirs: []string{"~/.kimi"}},
	{Name: "kiro-cli", DisplayName: "Kiro CLI", ProjectSkillsDir: ".kiro/skills", GlobalSkillsDir: "~/.kiro/skills", DetectDirs: []string{"~/.kiro"}},
	{Name: "kode", DisplayName: "Kode", ProjectSkillsDir: ".kode/skills", GlobalSkillsDir: "~/.kode/skills", DetectDirs: []string{"~/.kode"}},
	{Name: "lingma", DisplayName: "Lingma", ProjectSkillsDir: ".lingma/skills", GlobalSkillsDir: "~/.lingma/skills", DetectDirs: []string{"~/.lingma"}},
	{Name: "minimax-code", DisplayName: "MiniMax Code", ProjectSkillsDir: ".minimax/skills", GlobalSkillsDir: "~/.minimax/skills", DetectDirs: []string{"~/.minimax"}},
	{Name: "mistral-vibe", DisplayName: "Mistral Vibe", ProjectSkillsDir: ".vibe/skills", GlobalSkillsDir: "~/.vibe/skills", DetectDirs: []string{"~/.vibe"}},
	{Name: "neovate", DisplayName: "Neovate", ProjectSkillsDir: ".neovate/skills", GlobalSkillsDir: "~/.neovate/skills", DetectDirs: []string{"~/.neovate"}},
	{Name: "ona", DisplayName: "Ona", ProjectSkillsDir: ".ona/skills", GlobalSkillsDir: "~/.ona/skills", DetectDirs: []string{"~/.ona"}},
	{Name: "openclaw", DisplayName: "OpenClaw", ProjectSkillsDir: "skills", GlobalSkillsDir: "~/.openclaw/skills", DetectDirs: []string{"~/.openclaw"}},
	{Name: "opencode", DisplayName: "OpenCode", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.config/opencode/skills", DetectDirs: []string{"~/.config/opencode"}},
	{Name: "openhands", DisplayName: "OpenHands", ProjectSkillsDir: ".openhands/skills", GlobalSkillsDir: "~/.openhands/skills", DetectDirs: []string{"~/.openhands"}},
	{Name: "pi", DisplayName: "Pi", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.agents/skills", DetectDirs: []string{"~/.pi/agent"}},
	{Name: "qoder", DisplayName: "Qoder", ProjectSkillsDir: ".qoder/skills", GlobalSkillsDir: "~/.qoder/skills", DetectDirs: []string{"~/.qoder"}},
	{Name: "qoder-cn", DisplayName: "Qoder CN", ProjectSkillsDir: ".qoder/skills", GlobalSkillsDir: "~/.qoder-cn/skills", DetectDirs: []string{"~/.qoder-cn"}},
	{Name: "qwen-code", DisplayName: "Qwen Code", ProjectSkillsDir: ".qwen/skills", GlobalSkillsDir: "~/.qwen/skills", DetectDirs: []string{"~/.qwen"}},
	{Name: "reasonix", DisplayName: "Reasonix", ProjectSkillsDir: ".reasonix/skills", GlobalSkillsDir: "~/.reasonix/skills", DetectDirs: []string{"~/.reasonix"}},
	{Name: "replit", DisplayName: "Replit", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.config/agents/skills", DetectDirs: []string{"~/.config/replit"}},
	{Name: "trae", DisplayName: "Trae", ProjectSkillsDir: ".trae/skills", GlobalSkillsDir: "~/.trae/skills", DetectDirs: []string{"~/.trae"}},
	{Name: "trae-cn", DisplayName: "Trae CN", ProjectSkillsDir: ".trae/skills", GlobalSkillsDir: "~/.trae-cn/skills", DetectDirs: []string{"~/.trae-cn"}},
	{Name: "universal", DisplayName: "Universal", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.config/agents/skills", DetectDirs: []string{"~/.config/agents"}},
	{Name: "warp", DisplayName: "Warp", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.agents/skills", DetectDirs: []string{"~/.warp"}},
	{Name: "windsurf", DisplayName: "Windsurf", ProjectSkillsDir: ".windsurf/skills", GlobalSkillsDir: "~/.codeium/windsurf/skills", DetectDirs: []string{"~/.codeium/windsurf"}},
	{Name: "workbuddy", DisplayName: "WorkBuddy", ProjectSkillsDir: ".workbuddy/skills", GlobalSkillsDir: "~/.workbuddy/skills", DetectDirs: []string{"~/.workbuddy"}},
	{Name: "zcode", DisplayName: "ZCode", ProjectSkillsDir: ".zcode/skills", GlobalSkillsDir: "~/.zcode/skills", DetectDirs: []string{"~/.zcode"}},
	{Name: "zed", DisplayName: "Zed", ProjectSkillsDir: ".agents/skills", GlobalSkillsDir: "~/.agents/skills", DetectDirs: []string{"~/.config/zed"}},
}

// agentAliases provides convenient short names alongside canonical IDs.
var agentAliases = map[string]string{
	"agents": "codex",
	"claude": "claude-code",
	"gemini": "gemini-cli",
	"kiro":   "kiro-cli",
	"qwen":   "qwen-code",
	"kimi":   "kimi-code-cli",
}

func expandHome(home, p string) string {
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, filepath.FromSlash(p[2:]))
	}
	return filepath.FromSlash(p)
}

func lookupAgent(name string) (AgentSpec, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if alias, ok := agentAliases[key]; ok {
		key = alias
	}
	for _, a := range SupportedAgents {
		if a.Name == key {
			return a, true
		}
	}
	return AgentSpec{}, false
}

func (a AgentSpec) globalTarget(home string) string {
	return filepath.Join(expandHome(home, a.GlobalSkillsDir), SkillName)
}

func (a AgentSpec) projectTarget(projectRoot string) string {
	return filepath.Join(projectRoot, filepath.FromSlash(a.ProjectSkillsDir), SkillName)
}

func (a AgentSpec) detectedGlobal(home string) bool {
	for _, d := range a.DetectDirs {
		if info, err := os.Stat(expandHome(home, d)); err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

// isGenericProjectDir prevents auto-detection from polluting ordinary project
// directories like skills/ or data/ unless the user explicitly names that agent.
func isGenericProjectDir(rel string) bool {
	return rel == "skills" || rel == "data/skills"
}

func (a AgentSpec) detectedProject(projectRoot string) bool {
	if isGenericProjectDir(a.ProjectSkillsDir) {
		return false
	}
	top := strings.Split(a.ProjectSkillsDir, "/")[0]
	info, err := os.Stat(filepath.Join(projectRoot, top))
	return err == nil && info.IsDir()
}

func SupportedAgentNames() []string {
	names := make([]string, 0, len(SupportedAgents))
	for _, a := range SupportedAgents {
		names = append(names, a.Name)
	}
	slices.Sort(names)
	return names
}
