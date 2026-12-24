package com.neu.hospital.scheduling;

import org.springframework.boot.SpringApplication;
import org.springframework.boot.autoconfigure.SpringBootApplication;

@SpringBootApplication(scanBasePackages = "com.neu.hospital")
public class ExamSchedulingApplication {
    public static void main(String[] args) { SpringApplication.run(ExamSchedulingApplication.class, args); }
}
