CREATE DATABASE IF NOT EXISTS hospital_triage CHARACTER SET utf8mb4;
CREATE USER IF NOT EXISTS 'triage'@'%' IDENTIFIED BY 'hospital-triage-local';
GRANT ALL ON hospital_triage.* TO 'triage'@'%';
