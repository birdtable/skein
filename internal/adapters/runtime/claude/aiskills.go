package claude

// claude_ai_skills, the roster's switch for the account's synced claude.ai
// skills (G-528, G-458, #423): each one adds to every session's context, and
// Claude's own syncClaudeAiSkills turns them off. In a launch's --settings
// file it blocks and hides them for that session alone and moves nothing;
// Claude honours false only, since the sync is turned on for the account by
// the server. Read 2026-12-06 in Claude Code 2.1.337's settings schema.

// keySyncSkills is Claude's settings key for the account's synced skills.
const keySyncSkills = "syncClaudeAiSkills"

// aiSkills adds Claude's switch to out, a settings file's keys, where
// claude_ai_skills is false. Unset and true add nothing: Claude's own.
func aiSkills(out map[string]any, s SettingsSpec) {
	if s.ClaudeAISkills != nil && !*s.ClaudeAISkills {
		out[keySyncSkills] = false
	}
}
