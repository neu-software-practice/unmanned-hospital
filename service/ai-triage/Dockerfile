FROM maven:3.9.9-eclipse-temurin-17 AS build
WORKDIR /src
COPY pom.xml .
RUN mvn -B -q dependency:go-offline
COPY src src
RUN mvn -B -q -DskipTests package

FROM eclipse-temurin:17-jre-alpine
WORKDIR /app
COPY --from=build /src/target/ai-triage.jar app.jar
USER 65532
EXPOSE 8890
ENTRYPOINT ["java", "-jar", "/app/app.jar"]
