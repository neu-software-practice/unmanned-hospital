package com.neu.hospital.navigation;

import org.springframework.boot.context.properties.ConfigurationProperties;
import org.springframework.stereotype.Component;
import java.util.*;

/** Spoken names belong to the backend location catalog. */
@Component
@ConfigurationProperties(prefix="navigation-voice")
public class NavigationAliases {
    private Map<String, List<String>> aliases = Map.of();
    private Map<String, List<String>> corrections = Map.of();
    public Map<String, List<String>> getAliases() { return aliases; }
    public void setAliases(Map<String, List<String>> aliases) { this.aliases=aliases; }
    public Map<String, List<String>> getCorrections() { return corrections; }
    public void setCorrections(Map<String, List<String>> corrections) { this.corrections=corrections; }
    public List<String> forLocation(String id) {
        return aliases.getOrDefault(id,List.of()).stream().filter(Objects::nonNull)
                .map(String::strip).filter(alias->!alias.isEmpty()).distinct().toList();
    }
    public List<String> correctionsForLocation(String id) {
        return corrections.getOrDefault(id,List.of()).stream().filter(Objects::nonNull)
                .map(String::strip).filter(word->!word.isEmpty()).distinct().toList();
    }
}
