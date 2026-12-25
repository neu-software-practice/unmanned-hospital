ALTER TABLE inpatient_price_rules DROP CHECK chk_inpatient_partial_day_mode;
ALTER TABLE inpatient_price_rules
  DROP COLUMN auto_bill,
  DROP COLUMN partial_day_mode,
  DROP COLUMN transfer_day_charge,
  DROP COLUMN discharge_day_charge,
  DROP COLUMN admission_day_charge;
