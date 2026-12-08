package eventbus

import (
	"context"
	"fmt"

	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/glue"
	gluetypes "github.com/aws/aws-sdk-go-v2/service/glue/types"

	"github.com/BCBP-SOLUTIONS-FZC-LLC/platform-events/v2/pkg/events"
)

// NewGlueCodecFor builds the Glue encode/decode codec for region and
// endpoint. It resolves every produced schema's version from the Glue
// Schema Registry at startup; a schema not yet registered (or not AVAILABLE)
// fails fast so a deploy that outruns schema registration restarts until the
// version lands. The returned codec is wired into the SNS publisher through
// events.WithCodec and frames every published event in the Glue wire format.
//
// This is the only function in the service that names AWS SDK types
// (depguard rule events-glue); everywhere else events.Codec is used.
func NewGlueCodecFor(ctx context.Context, region, endpoint, registry string) (*events.GlueCodec, error) {
	opts := []func(*awsconfig.LoadOptions) error{}
	if region != "" {
		opts = append(opts, awsconfig.WithRegion(region))
	}
	awsCfg, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, fmt.Errorf("aws config: %w", err)
	}
	var gopts []func(*glue.Options)
	if endpoint != "" {
		gopts = append(gopts, func(o *glue.Options) { o.BaseEndpoint = &endpoint })
	}
	schemas, err := producedDefinitions()
	if err != nil {
		return nil, err
	}
	return events.NewGlueCodec(ctx, glueAdapter{c: glue.NewFromConfig(awsCfg, gopts...)}, events.GlueCodecConfig{
		Registry: registry,
		Schemas:  schemas,
	})
}

// glueAdapter adapts the AWS Glue SDK client to events.GlueClient.
// It is the only type in this file that names SDK types directly.
type glueAdapter struct{ c *glue.Client }

func (a glueAdapter) SchemaVersionByDefinition(ctx context.Context, registryName, schemaName, def string) (events.GlueSchemaVersion, error) {
	out, err := a.c.GetSchemaByDefinition(ctx, &glue.GetSchemaByDefinitionInput{
		SchemaId:         &gluetypes.SchemaId{SchemaName: &schemaName, RegistryName: &registryName},
		SchemaDefinition: &def,
	})
	if err != nil {
		return events.GlueSchemaVersion{}, err
	}
	id := ""
	if out.SchemaVersionId != nil {
		id = *out.SchemaVersionId
	}
	return events.GlueSchemaVersion{ID: id, Status: string(out.Status)}, nil
}

// producedDefinitions returns the ASCII-escaped JSON schema definitions for
// all produced event types, keyed by event type name, ready for GlueCodecConfig.
func producedDefinitions() (map[string]string, error) {
	defs := make(map[string]string, len(producedFiles))
	for _, name := range ProducedSchemaNames() {
		def, err := definition(schemasFS, name)
		if err != nil {
			return nil, fmt.Errorf("glue codec: load schema %q: %w", name, err)
		}
		defs[name] = def
	}
	return defs, nil
}
