FROM eclipse-temurin:17-jre
WORKDIR /app
COPY target/ai-triage.jar app.jar
USER 65532
EXPOSE 8890
ENTRYPOINT ["java", "-jar", "/app/app.jar"]
