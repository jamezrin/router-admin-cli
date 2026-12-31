package router

import "context"

// Change is an edit, action or upload that passed its checks, ready to be
// shown, confirmed and made. Types are erased, so that they all can be
// confirmed in the same way.
type Change struct {
	// Before and After are nil if there is none, or values of the data type. An
	// action has its input, and an upload its File, in After.
	Before, After any
	Impact        Impact
	// Unchanged means there is nothing to do.
	Unchanged bool
	// Harmless means that there is no need to ask.
	Harmless bool
	// Verified means that Do reads the change back.
	Verified bool
	// Secrets are the names of the secrets that change, as they all look the
	// same in Before and After.
	Secrets []string
	// Do makes the change once and waits for its outcome.
	Do func(ctx context.Context) error
}

// Plan checks an edit of a list. Do calls Save.
func Plan[T Item[T]](ctx context.Context, ed Editor[T], e Edit[T]) (Change, error) {
	return plan(ctx, ed, e, func(ctx context.Context) error { return Save(ctx, ed, e) })
}

// PlanSetting checks an edit of a setting. Do calls SaveSetting.
func PlanSetting[T any](ctx context.Context, s Setting[T], e Edit[T]) (Change, error) {
	return plan(ctx, s, e, func(ctx context.Context) error { return SaveSetting(ctx, s, e) })
}

func plan[T any](ctx context.Context, w Writer[T], e Edit[T], do func(context.Context) error) (c Change, err error) {
	c = Change{Unchanged: e.unchanged(), Verified: true, Do: do}
	if e.Before != nil {
		c.Before = *e.Before
	}
	if e.After != nil {
		c.After = *e.After
	}
	c.Secrets = changedSecrets(c.Before, c.After)
	if c.Unchanged {
		return c, nil
	}
	if err := w.Check(ctx, e); err != nil {
		return c, err
	}
	c.Impact, err = impactOf(ctx, w, e)
	return c, err
}

// PlanRun checks the input of an action. Do calls Run.
func PlanRun[In, Out any](ctx context.Context, a Action[In, Out], in In, emit func(Out)) (Change, error) {
	c := Change{After: in, Do: func(ctx context.Context) error { return Run(ctx, a, in, emit) }}
	_, c.Harmless = a.(Harmless)
	if err := a.Check(ctx, in); err != nil || c.Harmless {
		return c, err
	}
	var err error
	c.Impact, err = impactOf(ctx, a, in)
	return c, err
}

// PlanUpload checks a file. Do calls Upload.
func PlanUpload(ctx context.Context, u Uploader, f File) (Change, error) {
	c := Change{After: f, Do: func(ctx context.Context) error { return Upload(ctx, u, f) }}
	if err := checkFile(ctx, u, f); err != nil {
		return c, err
	}
	var err error
	c.Impact, err = impactOf(ctx, u, f)
	return c, err
}
