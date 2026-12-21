CREATE DATABASE IF NOT EXISTS hospital_pharmacy CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS 'pharmacy'@'%' IDENTIFIED BY 'hospital-pharmacy-local';
GRANT ALL ON hospital_pharmacy.* TO 'pharmacy'@'%';
CREATE DATABASE IF NOT EXISTS hospital_billing CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS 'billing'@'%' IDENTIFIED BY 'hospital-billing-local';
GRANT ALL ON hospital_billing.* TO 'billing'@'%';
CREATE DATABASE IF NOT EXISTS hospital_record CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS 'record'@'%' IDENTIFIED BY 'hospital-record-local';
GRANT ALL ON hospital_record.* TO 'record'@'%';
