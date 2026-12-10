package languages_test

import (
	"testing"

	"github.com/mini-maxit/worker/internal/runtimescript"

	"github.com/mini-maxit/worker/pkg/constants"
	"github.com/mini-maxit/worker/pkg/errors"
	"github.com/mini-maxit/worker/pkg/languages"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestString(t *testing.T) {
	assert.Equal(t, "CPP", languages.CPP.String())
	assert.Equal(t, "PYTHON", languages.PYTHON.String())
	assert.Empty(t, languages.LanguageType(99).String())
}

func TestGetDockerImage(t *testing.T) {
	img, err := languages.CPP.GetDockerImage("anything")
	require.NoError(t, err)
	assert.Equal(t, constants.RuntimeImagePrefix+"-cpp:"+runtimescript.ImageTag(), img)

	img, err = languages.PYTHON.GetDockerImage("3.11")
	require.NoError(t, err)
	assert.Equal(t, constants.RuntimeImagePrefix+"-python-3.11:"+runtimescript.ImageTag(), img)

	_, err = languages.PYTHON.GetDockerImage("2.7")
	require.ErrorIs(t, err, errors.ErrInvalidVersion)

	_, err = languages.LanguageType(99).GetDockerImage("1")
	require.ErrorIs(t, err, errors.ErrInvalidLanguageType)
}

func TestIsScriptingLanguage(t *testing.T) {
	assert.True(t, languages.PYTHON.IsScriptingLanguage())
	assert.False(t, languages.CPP.IsScriptingLanguage())
	assert.False(t, languages.LanguageType(99).IsScriptingLanguage())
}

func TestGetRunCommand(t *testing.T) {
	cmd, err := languages.PYTHON.GetRunCommand("solution.py")
	require.NoError(t, err)
	assert.Equal(t, []string{"python3", "./solution.py"}, cmd)

	cmd, err = languages.CPP.GetRunCommand("solution")
	require.NoError(t, err)
	assert.Equal(t, []string{"./solution"}, cmd)

	_, err = languages.CPP.GetRunCommand("sol; rm -rf /")
	require.Error(t, err)

	_, err = languages.LanguageType(99).GetRunCommand("solution")
	require.ErrorIs(t, err, errors.ErrInvalidLanguageType)
}

func TestGetMemoryLimitErrorPatterns(t *testing.T) {
	assert.Equal(t, []string{"MemoryError"}, languages.PYTHON.GetMemoryLimitErrorPatterns())
	assert.Contains(t, languages.CPP.GetMemoryLimitErrorPatterns(), "std::bad_alloc")
	assert.Empty(t, languages.LanguageType(99).GetMemoryLimitErrorPatterns())
}

func TestGetVersionFlag(t *testing.T) {
	flag, err := languages.GetVersionFlag(languages.CPP, "17")
	require.NoError(t, err)
	assert.Equal(t, "c++17", flag)

	_, err = languages.GetVersionFlag(languages.CPP, "98")
	require.ErrorIs(t, err, errors.ErrInvalidVersion)

	_, err = languages.GetVersionFlag(languages.LanguageType(99), "17")
	require.ErrorIs(t, err, errors.ErrInvalidLanguageType)
}

func TestParseLanguageType(t *testing.T) {
	lt, err := languages.ParseLanguageType("python")
	require.NoError(t, err)
	assert.Equal(t, languages.PYTHON, lt)

	lt, err = languages.ParseLanguageType("CPP")
	require.NoError(t, err)
	assert.Equal(t, languages.CPP, lt)

	_, err = languages.ParseLanguageType("rust")
	require.ErrorIs(t, err, errors.ErrInvalidLanguageType)
}

func TestGetSupportedLanguages(t *testing.T) {
	assert.ElementsMatch(t, []string{"CPP", "PYTHON"}, languages.GetSupportedLanguages())
}

func TestGetSupportedLanguagesWithVersions(t *testing.T) {
	payload := languages.GetSupportedLanguagesWithVersions()
	require.Len(t, payload.Languages, 2)
	for _, spec := range payload.Languages {
		switch spec.LanguageName {
		case "CPP":
			assert.Equal(t, "cpp", spec.Extension)
			assert.ElementsMatch(t, []string{"11", "14", "17", "20"}, spec.Versions)
		case "PYTHON":
			assert.Equal(t, "py", spec.Extension)
			assert.ElementsMatch(t, []string{"3.10", "3.11", "3.12"}, spec.Versions)
		default:
			t.Fatalf("unexpected language %q", spec.LanguageName)
		}
	}
}
