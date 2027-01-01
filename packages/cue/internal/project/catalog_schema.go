package project

import (
	"context"
	"fmt"
)

const catalogVersion = 8

// Create the current schema before publishing the project marker.
func (p *Project) initCatalog() error {
	c, err := p.beginCatalogTx(context.Background(), catalogCreate)
	if err != nil {
		return err
	}
	defer c.close()
	if err := c.ensureSceneBook(); err != nil {
		return err
	}
	for _, schema := range []string{
		briefReplacementsSchema, briefAnswerVersionsSchema, strategyChangesSchema, strategySchema, voiceSchema,
		voiceListeningSchema, voiceGenerationSchema, scriptVoiceSchema,
		recordingSchema, recordingReceiptSchema, recordingSwitchSchema, performanceNamesSchema, editNamesSchema,
		reviewObservationsSchema, transcriptSchema, decisionSchema, issueSchema, issueResolutionSchema,
		issueOutcomeSchema, regenerationSchema, regenerationGrantSchema, runReceiptsSchema,
		editSchema, proposalSchema, proposalReceiptsSchema, soundSchema, placementMixSchema, takeMarkSchema,
		recipeSchema, recordingQuoteSchema, pronunciationNoteSchema, pronunciationRevisionSchema, retainedAuditionSchema,
		roleAuditionSchema,
		mixArtifactSchema, programRenderSchema, programEditHistorySchema, programRepairSchema, deliverySchema,
		spendLedgerSchema, externalChargeSchema, spendSubmissionSchema, spendDeliverySchema, spendFalQueueSchema,
		providerRecordingSchema, manualChargeSchema, unusableCostSchema, recordedDeliverySchema,
		savedChangesSchema, sourceRevisionSchema,
	} {
		if _, err := c.ExecContext(c.ctx, schema); err != nil {
			return err
		}
	}
	if _, err := c.Exec(fmt.Sprintf("PRAGMA user_version = %d", catalogVersion)); err != nil {
		return err
	}
	return c.Commit()
}
