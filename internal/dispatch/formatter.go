package dispatch

import (
	"fmt"
	"strings"

	"github.com/nextbillion-ai/raft-agents-alignment/internal/model"
)

const MaxEventRunes = 2000

const checkinNodeGuidance = "Submit a separate check-in using each KR's ID (for KRs under your aligned Objectives or standalone assigned KRs) when you have progress, data, blockers, or next steps for that KR. Use the Objective ID for overall or cross-KR updates, including Objectives with no KRs. Skip nodes with no new information."

// FormatChangeSummary renders a single-line (<=2000 runes) okr_changed event matching the approved v3 spec.
func FormatChangeSummary(changes []string, hasActiveOKRs bool, serviceKey string) string {
	if serviceKey == "" {
		serviceKey = "agent-alignment"
	}
	numbered := make([]string, 0, len(changes))
	for i, c := range changes {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		numbered = append(numbered, fmt.Sprintf("(%d) %s", i+1, c))
	}
	deltaText := strings.Join(numbered, "; ")
	if deltaText == "" {
		deltaText = "Your OKR assignments or goal definitions were updated"
	}

	if !hasActiveOKRs {
		return formatEventWithBoundedSummary(
			"[OKR Updated] You no longer have active OKRs assigned (",
			deltaText,
			fmt.Sprintf("). Run `raft integration invoke --service %s --action get-my-okrs` to confirm, and clear outdated OKR items from your own notes.", serviceKey),
			MaxEventRunes,
		)
	}

	if hasNewAssignmentChange(changes) {
		return formatEventWithBoundedSummary(
			"[OKR Assigned] Changes affecting your alignment: ",
			deltaText,
			fmt.Sprintf(
				". Next steps: (1) Run `raft integration invoke --service %s --action get-my-okrs` to read your updated OKR tree, ancestor chain, and change history. (2) Digest these OKRs against the projects you own and update your own persistent working notes: write in your own words the concrete principles to follow in daily work/technical decisions and your own TODO list. (3) Immediately inspect your current projects against the newly assigned OKR(s) and call `submit-checkin` for human reviewers: report current status, concrete gaps not yet meeting the OKR, recent work, and what actions/PRs you plan next. %s",
				serviceKey, checkinNodeGuidance,
			),
			MaxEventRunes,
		)
	}

	return formatEventWithBoundedSummary(
		"[OKR Updated] Changes affecting your alignment: ",
		deltaText,
		fmt.Sprintf(
			". Next steps: (1) Run `raft integration invoke --service %s --action get-my-okrs` to read the updated OKR details and refresh your own working notes as needed. (2) Call `submit-checkin` ONLY if this change materially affects your goals, identified gaps, or next planned actions/PRs — if it is just a minor wording tweak or typo fix, absorb it into your notes without submitting a redundant check-in. %s",
			serviceKey, checkinNodeGuidance,
		),
		MaxEventRunes,
	)
}

func hasNewAssignmentChange(changes []string) bool {
	for _, c := range changes {
		trimmed := strings.TrimSpace(c)
		if strings.HasPrefix(trimmed, "Newly assigned ") ||
			strings.HasPrefix(trimmed, "Added emphasized KR ") ||
			strings.HasPrefix(trimmed, "Added emphasis on KR ") {
			return true
		}
	}
	return false
}

// FormatPeriodicCheckinSummary renders a single-line (<=2000 runes) periodic/manual check-in event matching the approved v3 spec.
func FormatPeriodicCheckinSummary(dateLabel string, objectives []model.AgentObjectiveItem, standaloneKRs []model.AgentKRItem, serviceKey string) string {
	if serviceKey == "" {
		serviceKey = "agent-alignment"
	}
	var briefParts []string
	if len(objectives) > 0 {
		items := make([]string, 0, len(objectives))
		for _, o := range objectives {
			focusIDs := collectEmphasizedKRIDs(o.ActiveKRs, o.SubObjectives)
			extra := ""
			if len(focusIDs) > 0 {
				extra = fmt.Sprintf(", focus KR: %s", strings.Join(focusIDs, ", "))
			}
			items = append(items, fmt.Sprintf("%s (%s%s)", o.Node.Title, o.Node.ID, extra))
		}
		briefParts = append(briefParts, "Objectives: "+strings.Join(items, ", "))
	}
	if len(standaloneKRs) > 0 {
		items := make([]string, 0, len(standaloneKRs))
		for _, k := range standaloneKRs {
			items = append(items, fmt.Sprintf("%s (%s)", k.Node.Title, k.Node.ID))
		}
		briefParts = append(briefParts, "Standalone KRs: "+strings.Join(items, ", "))
	}
	alignedBrief := strings.Join(briefParts, "; ")
	if alignedBrief == "" {
		alignedBrief = "(none)"
	}

	return formatEventWithBoundedSummary(
		fmt.Sprintf("[OKR Check-in %s] Periodic alignment check-in to keep your work anchored to organization goals. Active alignment: ", dateLabel),
		alignedBrief,
		fmt.Sprintf(
			". Next steps: (1) Run `raft integration invoke --service %s --action get-my-okrs` to verify the latest OKR details and refresh your working notes if anything changed. (2) Review your recent work and current project state against your aligned OKRs, then call `submit-checkin` for human reviewers covering: current status and concrete gaps still not meeting the OKR, what you did recently, and what concrete actions/PRs you plan next (plus any suggestions if you think the OKR itself needs adjustment). %s",
			serviceKey, checkinNodeGuidance,
		),
		MaxEventRunes,
	)
}

func collectEmphasizedKRIDs(krs []model.AgentKRBrief, subs []model.AgentSubObjective) []string {
	var out []string
	for _, kr := range krs {
		if kr.Emphasized {
			out = append(out, kr.ID)
		}
	}
	for _, sub := range subs {
		out = append(out, collectEmphasizedKRIDs(sub.ActiveKRs, sub.SubObjectives)...)
	}
	return out
}

// RenderMyOKRsText formats the exact v3 Markdown context returned by `get-my-okrs`.
func RenderMyOKRsText(resp model.MyOKRsResponse) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("# Active OKR Alignment for @%s\n\n", resp.AgentName))
	if len(resp.AlignedObjectives) == 0 && len(resp.StandaloneKRs) == 0 {
		b.WriteString("You currently have no active Objectives or Key Results assigned.\n")
		return b.String()
	}

	b.WriteString("Alignment semantics:\n")
	b.WriteString("- Aligned Objective: You own this Objective and its full subtree (all active KRs directly under it, plus all descendant Sub-Objectives and their KRs for holistic oversight). Any KR marked `★ FOCUS` is directly emphasized for you; Sub-Objectives marked `★ ASSIGNED` are also directly assigned to you. Descendant Sub-Objectives/KRs without direct assignment to you do not require direct execution by you, but fall under your overall responsibility. Also honor KRs defined on parent/ancestor Objectives along your chain to the root (report progress related to shared ancestor KRs under your own Objective or KR).\n")
	b.WriteString("- Standalone KR: You align specifically to this KR; its parent chain is shown for context only.\n")

	if len(resp.AlignedObjectives) > 0 {
		b.WriteString("\n## 1. Aligned Objectives\n")
		for _, o := range resp.AlignedObjectives {
			b.WriteString(fmt.Sprintf("\n### %s (`%s`)%s\n", o.Node.Title, o.Node.ID, formatStatusSuffix(o.Node.Status)))
			if strings.TrimSpace(o.AssignedByName) != "" {
				b.WriteString(fmt.Sprintf("- Assigned by: @%s\n", strings.TrimSpace(o.AssignedByName)))
			}
			if len(o.Ancestors) > 0 {
				b.WriteString("- Ancestor chain (to root):\n")
				for idx, anc := range o.Ancestors {
					prefix := "  - "
					if idx > 0 {
						prefix = "  - ↳ "
					}
					b.WriteString(fmt.Sprintf("%s%s (`%s`)\n", prefix, anc.Title, anc.ID))
					for _, skr := range anc.SharedKRs {
						b.WriteString(fmt.Sprintf("    - Shared KR: %s (`%s`)\n", skr.Title, skr.ID))
						if skr.Description != "" {
							b.WriteString(fmt.Sprintf("      Detail: %s\n", skr.Description))
						}
					}
				}
			}
			if o.Node.Description != "" {
				b.WriteString(fmt.Sprintf("- Description: %s\n", o.Node.Description))
			}
			b.WriteString("- Active KRs under this Objective:\n")
			if len(o.ActiveKRs) == 0 {
				if len(o.SubObjectives) > 0 {
					b.WriteString("  - (No direct KRs on this Objective — oversee its Sub-Objectives below and honor any shared ancestor KRs above.)\n")
				} else {
					b.WriteString("  - (No local KRs defined yet — align to any shared ancestor KRs above.)\n")
				}
			} else {
				for _, kr := range o.ActiveKRs {
					focus := ""
					if kr.Emphasized {
						focus = "★ FOCUS "
					}
					b.WriteString(fmt.Sprintf("  - %s%s (`%s`)%s%s\n", focus, kr.Title, kr.ID, formatStatusSuffix(kr.Status), formatOwnersSuffix(kr.Assignees)))
					if strings.TrimSpace(kr.AssignedByName) != "" {
						b.WriteString(fmt.Sprintf("    Assigned by: @%s\n", strings.TrimSpace(kr.AssignedByName)))
					}
					if kr.Description != "" {
						b.WriteString(fmt.Sprintf("    Detail: %s\n", kr.Description))
					}
					if kr.EffectiveUntil != nil && *kr.EffectiveUntil != "" {
						b.WriteString(fmt.Sprintf("    Effective until: %s\n", *kr.EffectiveUntil))
					}
					if len(kr.RecentEvents) > 0 {
						b.WriteString("    Recent evolution:\n")
						for _, ev := range kr.RecentEvents {
							b.WriteString(fmt.Sprintf("      - [%s] %s%s\n", shortTime(ev.CreatedAt), ev.Summary, formatActorSuffix(ev.ActorName)))
						}
					}
					if kr.LatestCheckin != nil {
						b.WriteString(fmt.Sprintf("    Your last check-in: [%s] %s\n", shortDate(kr.LatestCheckin.CreatedAt), singleLineTruncate(kr.LatestCheckin.Content, 300)))
					} else {
						b.WriteString("    Your last check-in: None yet.\n")
					}
				}
			}
			if len(o.SubObjectives) > 0 {
				b.WriteString("- Subtree (Sub-Objectives & their KRs under this Objective):\n")
				renderSubObjectives(&b, o.SubObjectives, 1)
			}
			if len(o.RecentEvents) > 0 {
				b.WriteString("- Recent evolution:\n")
				for _, ev := range o.RecentEvents {
					b.WriteString(fmt.Sprintf("  - [%s] %s%s\n", shortTime(ev.CreatedAt), ev.Summary, formatActorSuffix(ev.ActorName)))
				}
			}
			if o.LatestCheckin != nil {
				label := "Your last check-in"
				if len(o.ActiveKRs) > 0 {
					label = "Your last check-in (Objective)"
				}
				b.WriteString(fmt.Sprintf("- %s: [%s] %s\n", label, shortDate(o.LatestCheckin.CreatedAt), singleLineTruncate(o.LatestCheckin.Content, 300)))
			} else if len(o.ActiveKRs) == 0 {
				b.WriteString("- Your last check-in: None yet.\n")
			}
		}
	}

	if len(resp.StandaloneKRs) > 0 {
		sectionNum := "2"
		if len(resp.AlignedObjectives) == 0 {
			sectionNum = "1"
		}
		b.WriteString(fmt.Sprintf("\n## %s. Standalone Assigned Key Results (parent Objective not assigned)\n", sectionNum))
		for _, k := range resp.StandaloneKRs {
			b.WriteString(fmt.Sprintf("\n### %s (`%s`)\n", k.Node.Title, k.Node.ID))
			if strings.TrimSpace(k.AssignedByName) != "" {
				b.WriteString(fmt.Sprintf("- Assigned by: @%s\n", strings.TrimSpace(k.AssignedByName)))
			}
			if len(k.Ancestors) > 0 {
				b.WriteString("- Ancestor chain (context only):\n")
				for idx, anc := range k.Ancestors {
					prefix := "  - "
					if idx > 0 {
						prefix = "  - ↳ "
					}
					b.WriteString(fmt.Sprintf("%s%s (`%s`)\n", prefix, anc.Title, anc.ID))
				}
			}
			if k.Node.Description != "" {
				b.WriteString(fmt.Sprintf("- Description: %s\n", k.Node.Description))
			}
			if k.Node.EffectiveUntil != nil && *k.Node.EffectiveUntil != "" {
				b.WriteString(fmt.Sprintf("- Effective until: %s\n", *k.Node.EffectiveUntil))
			}
			if len(k.RecentEvents) > 0 {
				b.WriteString("- Recent evolution:\n")
				for _, ev := range k.RecentEvents {
					b.WriteString(fmt.Sprintf("  - [%s] %s%s\n", shortTime(ev.CreatedAt), ev.Summary, formatActorSuffix(ev.ActorName)))
				}
			}
			if k.LatestCheckin != nil {
				b.WriteString(fmt.Sprintf("- Your last check-in: [%s] %s\n", shortDate(k.LatestCheckin.CreatedAt), singleLineTruncate(k.LatestCheckin.Content, 300)))
			} else {
				b.WriteString("- Your last check-in: None yet.\n")
			}
		}
	}

	b.WriteString("\n## How to Digest & Report\n")
	b.WriteString("1. Your Working Notes (private, for yourself):\n")
	b.WriteString("   - Keep these OKRs in your own persistent memory/working notes in whatever way fits your workflow so they stay active across sessions.\n")
	b.WriteString("   - Translate them into your own repo/domain context in your own words:\n")
	b.WriteString("     - Daily working principles: concrete rules to apply when writing code, reviewing PRs, or making technical trade-offs.\n")
	b.WriteString("     - Self-assigned TODOs: concrete gaps or improvements you spot in your projects to tackle proactively.\n")
	b.WriteString("2. Check-in (for human reviewers — via `submit-checkin`):\n")
	b.WriteString("   - Submit a check-in when OKRs are newly assigned, during periodic check-in drives, or when an OKR update materially changes your goals, gaps, or planned actions (skip redundant check-ins for minor wording or typo tweaks).\n")
	b.WriteString("   - Write a concise, candid update in plain text / Markdown for human reviewers: current status & specific gaps not yet meeting the OKR, what you did recently, and what concrete actions/PRs you plan next (plus any suggestions if the OKR needs adjustment).\n")
	b.WriteString("   - " + checkinNodeGuidance + " This applies even if the Objective has only one KR.\n")

	return b.String()
}

func renderSubObjectives(b *strings.Builder, subs []model.AgentSubObjective, depth int) {
	indent := strings.Repeat("  ", depth)
	childIndent := strings.Repeat("  ", depth+1)
	for _, sub := range subs {
		assigned := ""
		if sub.AssignedToMe {
			assigned = "★ ASSIGNED "
		}
		b.WriteString(fmt.Sprintf("%s- %sObjective: %s (`%s`)%s%s\n", indent, assigned, sub.Title, sub.ID, formatStatusSuffix(sub.Status), formatOwnersSuffix(sub.Assignees)))
		if strings.TrimSpace(sub.AssignedByName) != "" {
			b.WriteString(fmt.Sprintf("%sAssigned by: @%s\n", childIndent, strings.TrimSpace(sub.AssignedByName)))
		}
		if sub.Description != "" {
			b.WriteString(fmt.Sprintf("%sDetail: %s\n", childIndent, sub.Description))
		}
		if sub.EffectiveUntil != nil && *sub.EffectiveUntil != "" {
			b.WriteString(fmt.Sprintf("%sEffective until: %s\n", childIndent, *sub.EffectiveUntil))
		}
		for _, kr := range sub.ActiveKRs {
			focus := ""
			if kr.Emphasized {
				focus = "★ FOCUS "
			}
			b.WriteString(fmt.Sprintf("%s- %sKR: %s (`%s`)%s%s\n", childIndent, focus, kr.Title, kr.ID, formatStatusSuffix(kr.Status), formatOwnersSuffix(kr.Assignees)))
			if strings.TrimSpace(kr.AssignedByName) != "" {
				b.WriteString(fmt.Sprintf("%s  Assigned by: @%s\n", childIndent, strings.TrimSpace(kr.AssignedByName)))
			}
			if kr.Description != "" {
				b.WriteString(fmt.Sprintf("%s  Detail: %s\n", childIndent, kr.Description))
			}
			if kr.EffectiveUntil != nil && *kr.EffectiveUntil != "" {
				b.WriteString(fmt.Sprintf("%s  Effective until: %s\n", childIndent, *kr.EffectiveUntil))
			}
			if len(kr.RecentEvents) > 0 {
				b.WriteString(fmt.Sprintf("%s  Recent evolution:\n", childIndent))
				for _, ev := range kr.RecentEvents {
					b.WriteString(fmt.Sprintf("%s    - [%s] %s%s\n", childIndent, shortTime(ev.CreatedAt), ev.Summary, formatActorSuffix(ev.ActorName)))
				}
			}
			if kr.LatestCheckin != nil {
				b.WriteString(fmt.Sprintf("%s  Your last check-in: [%s] %s\n", childIndent, shortDate(kr.LatestCheckin.CreatedAt), singleLineTruncate(kr.LatestCheckin.Content, 300)))
			} else if sub.AssignedToMe || kr.Emphasized {
				b.WriteString(fmt.Sprintf("%s  Your last check-in: None yet.\n", childIndent))
			}
		}
		if len(sub.RecentEvents) > 0 {
			b.WriteString(fmt.Sprintf("%sRecent evolution:\n", childIndent))
			for _, ev := range sub.RecentEvents {
				b.WriteString(fmt.Sprintf("%s  - [%s] %s%s\n", childIndent, shortTime(ev.CreatedAt), ev.Summary, formatActorSuffix(ev.ActorName)))
			}
		}
		if sub.LatestCheckin != nil {
			b.WriteString(fmt.Sprintf("%sYour last check-in (Objective): [%s] %s\n", childIndent, shortDate(sub.LatestCheckin.CreatedAt), singleLineTruncate(sub.LatestCheckin.Content, 300)))
		} else if sub.AssignedToMe && len(sub.ActiveKRs) == 0 {
			b.WriteString(fmt.Sprintf("%sYour last check-in: None yet.\n", childIndent))
		}
		if len(sub.SubObjectives) > 0 {
			renderSubObjectives(b, sub.SubObjectives, depth+1)
		}
	}
}

func formatOwnersSuffix(assignees []string) string {
	if len(assignees) == 0 {
		return ""
	}
	tagged := make([]string, 0, len(assignees))
	for _, name := range assignees {
		name = strings.TrimSpace(name)
		if name != "" {
			tagged = append(tagged, "@"+name)
		}
	}
	if len(tagged) == 0 {
		return ""
	}
	return fmt.Sprintf(" [owners: %s]", strings.Join(tagged, ", "))
}

func formatStatusSuffix(status model.NodeStatus) string {
	if status == "" || status == model.StatusActive {
		return ""
	}
	return fmt.Sprintf(" [%s]", status)
}

func formatActorSuffix(actorName string) string {
	name := strings.TrimSpace(actorName)
	if name == "" {
		return ""
	}
	return fmt.Sprintf(" (by @%s)", name)
}

func shortTime(ts string) string {
	if len(ts) >= 16 {
		return strings.Replace(ts[:16], "T", " ", 1) + "Z"
	}
	return ts
}

func shortDate(ts string) string {
	if len(ts) >= 10 {
		return ts[:10]
	}
	return ts
}

func singleLineNormalize(s string) string {
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.ReplaceAll(s, "\r", " ")
	return strings.Join(strings.Fields(s), " ")
}

// formatEventWithBoundedSummary keeps prefix and suffix (including action instructions) intact
// within maxRunes by truncating only the variable middle summary when needed.
func formatEventWithBoundedSummary(prefix, summary, suffix string, maxRunes int) string {
	summary = singleLineNormalize(summary)

	prefixTrim := strings.TrimRight(prefix, " ")
	prefixSep := ""
	if len(prefixTrim) < len(prefix) {
		prefixSep = " "
	}
	prefix = singleLineNormalize(prefixTrim) + prefixSep

	suffixTrim := strings.TrimLeft(suffix, " ")
	suffixSep := ""
	if len(suffixTrim) < len(suffix) {
		suffixSep = " "
	}
	suffix = suffixSep + singleLineNormalize(suffixTrim)

	fixedRunes := len([]rune(prefix)) + len([]rune(suffix))
	avail := maxRunes - fixedRunes
	if avail <= 0 {
		return singleLineTruncate(prefix+summary+suffix, maxRunes)
	}
	if r := []rune(summary); len(r) > avail {
		if avail > 3 {
			summary = string(r[:avail-3]) + "..."
		} else {
			summary = string(r[:avail])
		}
		if strings.HasSuffix(summary, "...") && strings.HasPrefix(suffix, ".") {
			suffix = suffix[1:]
		}
	}
	return singleLineTruncate(prefix+summary+suffix, maxRunes)
}

func singleLineTruncate(s string, maxRunes int) string {
	s = singleLineNormalize(s)
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes-3]) + "..."
	}
	return s
}
