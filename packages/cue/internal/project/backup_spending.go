package project

import "errors"

var ErrInheritedOrder = errors.New("a backup order is historical")

func (tx *catalogTx) disableInheritedSpending() error {
	if _, err := tx.Exec(`CREATE TABLE IF NOT EXISTS inherited_spend_grants (
		id TEXT PRIMARY KEY
	) STRICT;
	INSERT OR IGNORE INTO inherited_spend_grants SELECT id FROM spend_grants`); err != nil {
		return err
	}
	exists, err := tx.hasTable("recording_orders")
	if err != nil || !exists {
		return err
	}
	_, err = tx.Exec(`CREATE TABLE IF NOT EXISTS inherited_recording_orders (
		id TEXT PRIMARY KEY
	) STRICT;
	INSERT OR IGNORE INTO inherited_recording_orders SELECT id FROM recording_orders`)
	return err
}

func (tx *catalogTx) inheritedOrder(id string) (bool, error) {
	return tx.inheritedSpendingRef("inherited_recording_orders", id)
}

func (tx *catalogTx) inheritedSpendingRef(table, id string) (bool, error) {
	exists, err := tx.hasTable(table)
	if err != nil || !exists {
		return false, err
	}
	var inherited bool
	err = tx.QueryRow("SELECT EXISTS (SELECT 1 FROM "+table+" WHERE id = ?)", id).Scan(&inherited)
	return inherited, err
}

func (tx *catalogTx) requireLocalOrder(id string) error {
	inherited, err := tx.inheritedOrder(id)
	if inherited {
		return sceneProblem(ErrInheritedOrder, id, "prepare a new order in this project and obtain a new grant")
	}
	return err
}
