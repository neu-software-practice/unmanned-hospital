FROM maven:3.9.9-eclipse-temurin-21 AS build
WORKDIR /build
COPY pom.xml .
RUN mvn -B -q dependency:go-offline
COPY src src
RUN mvn -B -q -DskipTests package

FROM eclipse-temurin:21-jre
WORKDIR /app
COPY --from=build /build/target/member-a-exam-scheduling-0.1.0.jar app.jar
USER 65532
EXPOSE 8891
ENTRYPOINT ["java", "-jar", "app.jar"]
