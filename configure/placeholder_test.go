package configure

import (
	"testing"

	binderpkg "github.com/go-kid/ioc/configure/binder"
	"github.com/go-kid/ioc/configure/loader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func initConfig(t *testing.T, yamls ...string) (Configure, error) {
	t.Helper()
	c := NewConfigure()
	c.SetBinder(binderpkg.NewViperBinder("yaml"))
	for _, y := range yamls {
		c.AddLoaders(loader.NewRawLoader([]byte(y)))
	}
	return c, c.Initialize()
}

func TestPlaceholderReferencesOtherKeys(t *testing.T) {
	c, err := initConfig(t, `
AppConfig:
  Env: dev
Runtime:
  clusterKey: ${AppConfig.Env}
  publicFileURL: https://api.${AppConfig.Env}.iglooinsure.com/v1/files
  hosts:
    - a.${appconfig.env}
    - b
`)
	require.NoError(t, err)
	assert.Equal(t, "dev", c.Get("Runtime.clusterKey"))
	assert.Equal(t, "https://api.dev.iglooinsure.com/v1/files", c.Get("runtime.publicfileurl"))
	assert.Equal(t, []any{"a.dev", "b"}, c.Get("Runtime.hosts"))
	assert.Equal(t, "dev", c.Get("Runtime").(map[string]any)["clusterkey"])
}

func TestPlaceholderUsesMergedValuesAcrossLoaders(t *testing.T) {
	c, err := initConfig(t,
		"env: dev\nurl: https://api.${env}.example.com\n",
		"env: qa\n",
	)
	require.NoError(t, err)
	assert.Equal(t, "https://api.qa.example.com", c.Get("url"))
}

func TestPlaceholderKeepsReferencedType(t *testing.T) {
	c, err := initConfig(t, `
base:
  port: 8080
  enabled: true
  tags: [x, y]
  db: {host: h}
copy:
  port: ${base.port}
  enabled: ${base.enabled}
  tags: ${base.tags}
  db: ${base.db}
  addr: "h:${base.port}"
  firstTag: ${base.tags.0}
`)
	require.NoError(t, err)
	assert.Equal(t, 8080, c.Get("copy.port"))
	assert.Equal(t, true, c.Get("copy.enabled"))
	assert.Equal(t, []any{"x", "y"}, c.Get("copy.tags"))
	assert.Equal(t, "h", c.Get("copy.db.host"))
	assert.Equal(t, "h:8080", c.Get("copy.addr"))
	assert.Equal(t, "x", c.Get("copy.firstTag"))
}

func TestPlaceholderChainsAndNestedDefaults(t *testing.T) {
	c, err := initConfig(t, `
a: ${b}-a
b: ${c}-b
c: c
fallback: ${missing.key:${c}}
emptyDefault: x${missing.key:}y
dynamicKey: ${${keyName}}
keyName: c
`)
	require.NoError(t, err)
	assert.Equal(t, "c-b-a", c.Get("a"))
	assert.Equal(t, "c", c.Get("fallback"))
	assert.Equal(t, "xy", c.Get("emptyDefault"))
	assert.Equal(t, "c", c.Get("dynamicKey"))
}

func TestPlaceholderDefaultMayContainColon(t *testing.T) {
	c, err := initConfig(t, `url: ${missing:http://localhost:8080}`)
	require.NoError(t, err)
	assert.Equal(t, "http://localhost:8080", c.Get("url"))
}

func TestPlaceholderFallsBackToEnvironment(t *testing.T) {
	t.Setenv("IOC_TEST_POD_ENV", "staging")
	c, err := initConfig(t, `
env: ${IOC_TEST_POD_ENV:dev}
missing: ${IOC_TEST_UNSET_VAR:dev}
fromConfig: ${env}
`)
	require.NoError(t, err)
	assert.Equal(t, "staging", c.Get("env"))
	assert.Equal(t, "dev", c.Get("missing"))
	assert.Equal(t, "staging", c.Get("fromConfig"))
}

func TestPlaceholderConfigTakesPrecedenceOverEnvironment(t *testing.T) {
	t.Setenv("region", "from-env")
	c, err := initConfig(t, "region: from-config\nvalue: ${region}\n")
	require.NoError(t, err)
	assert.Equal(t, "from-config", c.Get("value"))
}

func TestPlaceholderEscapeAndUnclosed(t *testing.T) {
	c, err := initConfig(t, `
escaped: '\${not.a.ref}'
unclosed: ${abc
`)
	require.NoError(t, err)
	assert.Equal(t, "${not.a.ref}", c.Get("escaped"))
	assert.Equal(t, "${abc", c.Get("unclosed"))
}

func TestPlaceholderUnresolvedFails(t *testing.T) {
	_, err := initConfig(t, `
whole: ${IOC_TEST_UNSET_VAR}
nested:
  partial: x-${missing.key}
list:
  - ${IOC_TEST_UNSET_VAR}
`)
	require.ErrorIs(t, err, ErrUnresolvablePlaceholder)
	assert.Contains(t, err.Error(), "whole: ${IOC_TEST_UNSET_VAR}")
	assert.Contains(t, err.Error(), "nested.partial: ${missing.key}")
	assert.Contains(t, err.Error(), "list[0]: ${IOC_TEST_UNSET_VAR}")
}

func TestPlaceholderCircularReference(t *testing.T) {
	_, err := initConfig(t, "a: ${b}\nb: x${a}\n")
	require.ErrorIs(t, err, ErrCircularPlaceholder)

	_, err = initConfig(t, "self: ${self}\n")
	require.ErrorIs(t, err, ErrCircularPlaceholder)
}

func TestPlaceholderResolvesInsideReferencedMap(t *testing.T) {
	c, err := initConfig(t, `
env: dev
src:
  host: api.${env}.example.com
  hosts:
    - a.${env}
copy: ${src}
`)
	require.NoError(t, err)
	assert.Equal(t, "api.dev.example.com", c.Get("copy.host"))
	assert.Equal(t, []any{"a.dev"}, c.Get("copy.hosts"))
	assert.Equal(t, "api.dev.example.com", c.Get("src.host"))
}

func TestPlaceholderKeepsSiblingKeysOfResolvedValues(t *testing.T) {
	c, err := initConfig(t, `
AppConfig:
  Env: dev
EinoADKConfig:
  defaults:
    trace:
      host: https://lf
      env: ${AppConfig.Env}
      tags: ["${AppConfig.Env}", x]
    prompt:
      label: ${AppConfig.Env}
`)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{
		"defaults": map[string]any{
			"trace":  map[string]any{"host": "https://lf", "env": "dev", "tags": []any{"dev", "x"}},
			"prompt": map[string]any{"label": "dev"},
		},
	}, c.Get("EinoADKConfig"))
	assert.Equal(t, "https://lf", c.Get("EinoADKConfig.defaults.trace").(map[string]any)["host"])
	assert.Equal(t, "dev", c.Get("appconfig.env"))
}
