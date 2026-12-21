package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/shellghostt/envdoctor/internal/diagnostic"
	"github.com/shellghostt/envdoctor/internal/fix"
	"github.com/shellghostt/envdoctor/internal/report"
	"github.com/spf13/cobra"
)

func (a *App) newFixCommand() *cobra.Command {
	var yes, list bool
	var rule, profile, undo, resume string
	cmd := &cobra.Command{Use: "fix", Short: "Preview guarded missing-PATH cleanup; apply only with --yes", Args: cobra.NoArgs}
	cmd.Flags().BoolVar(&yes, "yes", false, "apply the previewed operation or recovery step")
	cmd.Flags().StringVar(&rule, "rule", "ENV003", "rule to plan; only ENV003 has an automatic action")
	cmd.Flags().StringVar(&profile, "profile", "", "select an existing static literal profile inside your home")
	cmd.Flags().BoolVar(&list, "list", false, "list private recovery record IDs and states without changes")
	cmd.Flags().StringVar(&undo, "undo", "", "preview undo of a recorded fix; add --yes to restore")
	cmd.Flags().StringVar(&resume, "resume", "", "preview an interrupted operation; add --yes to resume")
	cmd.RunE = func(cmd *cobra.Command, _ []string) error {
		operations := 0
		for _, set := range []bool{list, cmd.Flags().Changed("undo"), cmd.Flags().Changed("resume")} {
			if set {
				operations++
			}
		}
		if operations > 1 || operations > 0 && (cmd.Flags().Changed("profile") || cmd.Flags().Changed("rule")) || list && yes {
			return fmt.Errorf("--list, --undo and --resume are exclusive and cannot select another target")
		}
		if cmd.Flags().Changed("undo") && !fix.ValidRecordID(undo) || cmd.Flags().Changed("resume") && !fix.ValidRecordID(resume) {
			return fmt.Errorf("recovery ID must be 32 lowercase hexadecimal characters")
		}
		if cmd.Flags().Changed("profile") && profile == "" {
			return fmt.Errorf("--profile requires an existing file")
		}
		if !a.Engine.HasRule(rule) {
			return fmt.Errorf("rule is not registered in this build")
		}
		ctx, cancel := context.WithTimeout(cmd.Context(), 30*time.Second)
		defer cancel()
		home, err := a.HomeDir()
		if err != nil {
			return toolFailure{fix.ErrScope}
		}
		manager := fix.Manager{Home: home, Now: a.Now, Planner: fix.Planner{Engine: a.Engine}}
		if list {
			records, e := manager.List(ctx)
			if e != nil {
				return toolFailure{e}
			}
			if len(records) == 0 {
				return outputFix(a.Stdout, "No fix history.\n")
			}
			for _, r := range records {
				if e = outputFix(a.Stdout, "%s  %s  %s  %s\n", r.ID, r.State, r.RuleID, report.VisibleText(r.Target.Path)); e != nil {
					return e
				}
			}
			return nil
		}
		if operations > 0 {
			id := undo
			if resume != "" {
				id = resume
			}
			r, e := a.previewRecovery(ctx, manager, id, undo != "")
			if e != nil {
				return e
			}
			if !yes {
				return outputFix(a.Stdout, "Preview only. Add --yes to update this recorded operation.\n")
			}
			if undo != "" {
				r, err = manager.Undo(ctx, id)
			} else {
				r, err = manager.Resume(ctx, id)
			}
			if err != nil {
				return toolFailure{err}
			}
			return outputFix(a.Stdout, "%s: %s.\n", r.ID, r.State)
		}
		if rule != "ENV003" {
			metadata, _ := diagnostic.LookupRule(rule)
			if err = outputFix(a.Stdout, "%s: manual instructions only; no live diagnosis or automatic change.\n", rule); err != nil {
				return err
			}
			for _, step := range metadata.ManualSteps {
				if err = outputFix(a.Stdout, "  %s\n", report.VisibleText(step)); err != nil {
					return err
				}
			}
			a.exitCode = ExitWarning
			return nil
		}
		target, err := fix.DefaultTarget(home, profile, a.Getenv("SHELL"))
		if errors.Is(err, fix.ErrManual) || errors.Is(err, fix.ErrScope) {
			return a.manualFix(err.Error(), nil)
		}
		if err != nil {
			return toolFailure{err}
		}
		plan, err := manager.Planner.Build(ctx, target)
		if errors.Is(err, fix.ErrManual) || errors.Is(err, fix.ErrScope) {
			return a.manualFix(err.Error(), nil)
		}
		if err != nil {
			return toolFailure{err}
		}
		if plan.Manual {
			return a.manualFix(plan.Reason, plan.Commands)
		}
		if err = writeFixPreview(a.Stdout, plan.Target, plan.BeforeValue, plan.AfterValue); err != nil {
			return err
		}
		if !plan.Changed() {
			return outputFix(a.Stdout, "No eligible missing literal PATH entries; unknown entries are retained.\n")
		}
		if !yes {
			return outputFix(a.Stdout, "Preview only. Add --yes to apply. No files, registry values or history were changed.\n")
		}
		manager.Notify = func(r fix.Record) error { return outputFix(a.Stdout, "Recovery ID: %s\n", r.ID) }
		r, err := manager.Apply(ctx, target, plan)
		if err != nil {
			return toolFailure{err}
		}
		return outputFix(a.Stdout, "%s: applied and persisted value verified. Reload the selected profile or use a fresh login session; existing process environments are unchanged.\nUndo: envdoctor fix --undo %s --yes\n", r.ID, r.ID)
	}
	return cmd
}

func outputFix(w io.Writer, format string, args ...any) error {
	_, err := fmt.Fprintf(w, format, args...)
	if err != nil {
		return toolFailure{errors.New("could not write remediation output; inspect fix --list if an operation had started")}
	}
	return nil
}
func writeFixPreview(w io.Writer, target fix.TargetSpec, before, after string) error {
	return outputFix(w, "ENV003 target: %s\nBefore PATH: %s\nAfter PATH:  %s\n", report.VisibleText(target.Path), report.VisibleText(before), report.VisibleText(after))
}
func (a *App) manualFix(reason string, commands []string) error {
	a.exitCode = ExitWarning
	if err := outputFix(a.Stdout, "Manual only: %s. No action is executed, including with --yes.\n", report.VisibleText(reason)); err != nil {
		return err
	}
	for _, command := range commands {
		if err := outputFix(a.Stdout, "  %s\n", report.VisibleText(command)); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) previewRecovery(ctx context.Context, manager fix.Manager, id string, undo bool) (fix.Record, error) {
	records, err := manager.List(ctx)
	if err != nil {
		return fix.Record{}, toolFailure{err}
	}
	var r fix.Record
	found := false
	for _, candidate := range records {
		if candidate.ID == id {
			r = candidate
			found = true
			break
		}
	}
	if !found {
		return r, toolFailure{fix.ErrNotFound}
	}
	if err = outputFix(a.Stdout, "Recovery ID: %s (%s)\n", r.ID, r.State); err != nil {
		return r, err
	}
	if r.State == "undone" || !undo && r.State == "applied" {
		return r, outputFix(a.Stdout, "Recorded operation is already complete; no target write.\n")
	}
	target, err := fix.OpenTarget(manager.Home, r.Target)
	if err != nil {
		return r, toolFailure{err}
	}
	actual, err := target.Read(ctx)
	if err != nil {
		return r, toolFailure{err}
	}
	if !actual.Equal(r.Before) && !actual.Equal(r.After) {
		return r, toolFailure{fix.ErrConflict}
	}
	desired := r.After
	if undo || r.State == "undo-prepared" {
		desired = r.Before
	}
	before, err := target.Value(actual)
	if err != nil {
		return r, toolFailure{err}
	}
	after, err := target.Value(desired)
	if err != nil {
		return r, toolFailure{err}
	}
	if strings.ContainsRune(before, 0) || strings.ContainsRune(after, 0) {
		return r, toolFailure{fix.ErrJournal}
	}
	return r, writeFixPreview(a.Stdout, r.Target, before, after)
}
