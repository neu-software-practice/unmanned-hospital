package com.neusoft.triage.navigation;

import com.neusoft.triage.ApiException;
import java.util.List;
import java.util.Map;
import org.springframework.jdbc.core.simple.JdbcClient;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RestController;

/** Descriptions never create navigation nodes, paths or selectable destinations. */
@RestController
class NavigationPlaceController {
    private final JdbcClient jdbc;

    NavigationPlaceController(JdbcClient jdbc) { this.jdbc = jdbc; }

    record Place(String id, String name, int floor, String description, long version) {}
    record Edit(String id, String description, Long version) {}

    @GetMapping({"/v1/ai-triage/navigation/place-descriptions", "/v1/admin/navigation-places"})
    Map<String, List<Place>> list() {
        return Map.of("items", jdbc.sql("""
                SELECT place_id, name, floor, description, version FROM ai_triage_navigation_places
                 ORDER BY floor, name, place_id
                """).query((row, index) -> new Place(row.getString("place_id"), row.getString("name"),
                        row.getInt("floor"), row.getString("description"), row.getLong("version"))).list());
    }

    @PutMapping("/v1/admin/navigation-places")
    Map<String, Boolean> update(@RequestBody Edit edit) {
        if (edit.id() == null || edit.id().isBlank() || edit.id().length() > 100
                || edit.description() == null || edit.version() == null || edit.version() < 0
                || edit.description().strip().codePointCount(0, edit.description().strip().length()) > 1000) {
            throw new ApiException(40001, "请填写不超过1000字的地点介绍，并提供有效版本");
        }
        int updated = jdbc.sql("""
                UPDATE ai_triage_navigation_places SET description=:description, version=version+1
                 WHERE place_id=:id AND version=:version
                """).param("description", edit.description().strip()).param("id", edit.id())
                .param("version", edit.version()).update();
        if (updated == 0) {
            if (jdbc.sql("SELECT COUNT(*) FROM ai_triage_navigation_places WHERE place_id=:id")
                    .param("id", edit.id()).query(Long.class).single() == 0) {
                throw new ApiException(40401, "地点资料不存在");
            }
            throw new ApiException(40901, "地点资料已更新，请刷新后重新编辑");
        }
        return Map.of("updated", true);
    }
}
