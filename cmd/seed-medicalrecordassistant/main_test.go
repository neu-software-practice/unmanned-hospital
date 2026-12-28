package main

import (
	"context"
	"slices"
	"testing"

	mra "github.com/neu-software-practice/unmanned-hospital/kitex_gen/medicalrecordassistant"
)

type demoReadinessStore struct {
	standard     *mra.WardStandardDTO
	nurseStation *mra.NurseStationDTO
	bed          *mra.BedDTO
}

func (s *demoReadinessStore) CreateWardStandard(
	_ context.Context, item *mra.WardStandardDTO, _, _ string,
) (*mra.WardStandardDTO, error) {
	if s.standard != nil {
		return s.standard, nil
	}
	created := *item
	created.StandardVersion = 1
	created.Status = "DRAFT"
	created.Version = 1
	s.standard = &created
	return s.standard, nil
}

func (s *demoReadinessStore) PublishWardStandard(
	_ context.Context, standardID string, expectedVersion int64, _, _, _ string,
) (*mra.WardStandardDTO, error) {
	if s.standard.StandardId == standardID && s.standard.Version == expectedVersion {
		published := *s.standard
		published.Status = "PUBLISHED"
		published.Version++
		s.standard = &published
	}
	return s.standard, nil
}

func (s *demoReadinessStore) CreateNurseStation(
	_ context.Context, item *mra.NurseStationDTO, _, _ string,
) (*mra.NurseStationDTO, error) {
	if s.nurseStation == nil {
		created := *item
		s.nurseStation = &created
	}
	return s.nurseStation, nil
}

func (s *demoReadinessStore) AssignBedNurseStation(
	_ context.Context, _, nurseStationID string, expectedVersion int64, _, _, _ string,
) (*mra.BedDTO, error) {
	if s.bed.Version == expectedVersion {
		updated := *s.bed
		updated.NurseStationId = nurseStationID
		updated.Version++
		s.bed = &updated
	}
	return s.bed, nil
}

func TestDemoSeedCreatesPublishedWardStandardAndBoundNurseStation(t *testing.T) {
	store := &demoReadinessStore{
		bed: &mra.BedDTO{BedId: "BED_DEMO_01", WardId: "WARD_DEMO_01", Version: 1},
	}

	if err := seedDemoWardStandard(t.Context(), store, "WARD_DEMO_01", 1_000); err != nil {
		t.Fatalf("seed ward standard: %v", err)
	}
	if err := seedDemoNurseStation(
		t.Context(), store, "WARD_DEMO_01", "BED_DEMO_01", store.bed.Version, 1_000,
	); err != nil {
		t.Fatalf("seed nurse station: %v", err)
	}

	if store.standard.Status != "PUBLISHED" ||
		!slices.Equal(store.standard.SupportedCareLevels, []string{"LEVEL_2"}) ||
		store.standard.WardType != "GENERAL" {
		t.Fatalf("ward standard=%+v", store.standard)
	}
	if store.nurseStation.WardId != "WARD_DEMO_01" ||
		store.nurseStation.Name != "演示病区护士站" ||
		store.bed.NurseStationId != store.nurseStation.NurseStationId ||
		store.bed.Version != 2 {
		t.Fatalf("station=%+v bed=%+v", store.nurseStation, store.bed)
	}
}
