package com.neu.hospital.scheduling.catalog;

import org.springframework.boot.context.properties.ConfigurationProperties;
import org.springframework.stereotype.Component;
import java.util.*;

/** Display names are keyed by source and examination ID, never by room. */
@Component
@ConfigurationProperties(prefix="exam-display")
public class ExamItemCatalog {
    public record Item(String sourceSystem, String examItemId, String name) {}
    private List<Item> items = List.of();
    public List<Item> getItems() { return items; }
    public void setItems(List<Item> items) { this.items=items; }
    public String name(String source, String id) {
        return items.stream().filter(item->Objects.equals(source,item.sourceSystem()) && Objects.equals(id,item.examItemId()))
                .map(Item::name).filter(name->name!=null && !name.isBlank()).findFirst().orElse("未配置检查项目");
    }
}
