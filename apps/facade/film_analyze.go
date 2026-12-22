package facade

import (
	"context"
	"errors"
	"log"
	"strings"

	"github.com/ez-gen/ez-gen-api/apps/services/modelark"
)

// filmAnalyze asks the planner once more when its answer was unusable before the facade could
// read it: the analyzers refuse an answer without valid JSON (an unescaped quote in a Thai line,
// often around an @name) or one cut at the output limit, and that used to fail the plan at once,
// before the facade's own "answer again with valid JSON" retry could run.
func (f *FilmFacade) filmAnalyze(c context.Context, model, prompt string) (string, error) {
	text, e := f.options.Analyzer.Analyze(c, model, prompt)
	var se *modelark.StoryAnalysisError
	if e == nil || !errors.As(e, &se) || se.Code != "ANALYSIS_INVALID_OUTPUT" || c.Err() != nil {
		return text, e
	}
	retry := prompt + "\nYour previous answer could not be used because it was not valid JSON. Answer again with valid JSON only: every double quote inside a string escaped as \\\" (write character names as @name, never inside quotes), numbers as numbers, no comments, no trailing commas, nothing before or after the JSON."
	if strings.Contains(e.Error(), "max_tokens") {
		retry = prompt + "\nYour previous answer was cut off because it was too long. Answer again much more briefly: change only what the request needs, keep every text field short, leave out fields you do not change, and return valid JSON only."
	}
	log.Printf("film: planner answer unusable (%v), asking once more", e)
	return f.options.Analyzer.Analyze(c, model, retry)
}
