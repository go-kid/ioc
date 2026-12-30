package ioc

import (
	"context"
	"testing"

	"github.com/go-kid/ioc/app"
	"github.com/go-kid/ioc/configure/loader"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type runDependency struct{}

type runComponent struct {
	Dependency *runDependency `wire:""`
}

type runContextKey struct{}

type contextAwareComponent struct {
	value any
}

func (c *contextAwareComponent) Init(ctx context.Context) error {
	c.value = ctx.Value(runContextKey{})
	return nil
}

func TestRegisterIsConsumedByNextRun(t *testing.T) {
	registerHandlers = nil
	t.Cleanup(func() { registerHandlers = nil })

	component := &runComponent{}
	dependency := &runDependency{}
	Register(component, dependency)
	require.NotEmpty(t, registerHandlers)

	a, err := Run(app.SkipRunners())
	require.NoError(t, err)
	t.Cleanup(a.Close)
	assert.Same(t, dependency, component.Dependency)
	assert.Empty(t, registerHandlers)
}

func TestRunWithContextPropagatesToInitialization(t *testing.T) {
	component := &contextAwareComponent{}
	ctx := context.WithValue(context.Background(), runContextKey{}, "context-value")

	a, err := RunWithContext(ctx, app.SkipRunners(), app.SetComponents(component))
	require.NoError(t, err)
	t.Cleanup(a.Close)
	assert.Equal(t, "context-value", component.value)
}

type placeholderRuntimeConfig struct {
	ClusterKey    string   `yaml:"clusterKey"`
	PublicFileURL string   `yaml:"publicFileURL"`
	Port          int      `yaml:"port"`
	KafkaAddr     []string `yaml:"kafkaAddr"`
	Timeout       int      `yaml:"timeout"`
}

type placeholderComponent struct {
	Runtime placeholderRuntimeConfig `prefix:"Runtime"`
	Stage   string                   `value:"${Runtime.stage}"`
}

func TestRunResolvesConfigurationPlaceholders(t *testing.T) {
	c := &placeholderComponent{}
	RunTest(t,
		app.SetComponents(c),
		app.SetConfigLoader(loader.NewRawLoader([]byte(`
Kafka:
  addr:
    - addr1
    - addr2
AppConfig:
  Env: dev
  Port: 8080
Runtime:
  clusterKey: ${AppConfig.Env}
  stage: ${AppConfig.Env}
  port: ${AppConfig.Port}
  kafkaAddr: ${Kafka.addr}
  timeout: 30
  publicFileURL: https://api.${AppConfig.Env}.iglooinsure.com/v1/insurforge/public/files
`))),
	)
	assert.Equal(t, placeholderRuntimeConfig{
		ClusterKey:    "dev",
		PublicFileURL: "https://api.dev.iglooinsure.com/v1/insurforge/public/files",
		Port:          8080,
		KafkaAddr:     []string{"addr1", "addr2"},
		Timeout:       30,
	}, c.Runtime)
	assert.Equal(t, "dev", c.Stage)
}
