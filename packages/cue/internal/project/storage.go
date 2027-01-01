package project

type StorageReport struct {
	Identity
	ProjectBytes  int64             `json:"project_bytes"`
	PlaybackBytes int64             `json:"playback_bytes"`
	Usage         map[string]int64  `json:"usage"`
	FreedBytes    *int64            `json:"freed_bytes,omitempty"`
	Originals     *StorageOriginals `json:"originals,omitempty"`
}

func (p *Project) Storage(verify, clear bool, playback PlaybackStore) (StorageReport, error) {
	var report StorageReport
	var err error
	if verify {
		var originals map[string]*StorageOriginalProblem
		err = p.readCatalogMode(catalogProbe, func(tx *catalogTx) error {
			report.Identity, err = tx.identity(p.initial)
			if err == nil {
				originals, err = p.storageOriginals(tx)
			}
			return err
		})
		if err == nil {
			report.Originals = p.verifyStorageOriginals(originals)
		}
	} else {
		err = p.readCatalogMode(catalogProbe, func(tx *catalogTx) error {
			report.Identity, err = tx.identity(p.initial)
			return err
		})
	}
	if err != nil {
		return StorageReport{}, err
	}
	measure := func() error {
		report.ProjectBytes, report.Usage, err = p.measureStorage(report.Originals)
		if err == nil {
			report.PlaybackBytes, err = playback.measureStorage()
		}
		return err
	}
	if err := measure(); err != nil {
		return StorageReport{}, err
	}
	if clear {
		projectFreed, err := p.clearStorage()
		if err != nil {
			return StorageReport{}, err
		}
		playbackFreed, err := playback.clearStorage()
		if err != nil {
			return StorageReport{}, err
		}
		if err := measure(); err != nil {
			return StorageReport{}, err
		}
		report.FreedBytes = new(projectFreed + playbackFreed)
	}
	return report, nil
}
