package project

type StorageReport struct {
	Identity
	ProjectBytes int64             `json:"project_bytes"`
	Usage        map[string]int64  `json:"usage"`
	Originals    *StorageOriginals `json:"originals,omitempty"`
}

func (p *Project) Storage(verify bool) (StorageReport, error) {
	var report StorageReport
	var originals map[string]*StorageOriginalProblem
	err := p.readCatalog(func(tx *catalogTx) error {
		var err error
		report.Identity, err = tx.identity(p.initial)
		if err != nil || tx == nil || !verify {
			return err
		}
		originals, err = tx.storageOriginals()
		return err
	})
	if err != nil {
		return StorageReport{}, err
	}
	if verify {
		report.Originals = p.verifyStorageOriginals(originals)
	}
	report.ProjectBytes, report.Usage, err = p.measureStorage(report.Originals)
	return report, err
}
