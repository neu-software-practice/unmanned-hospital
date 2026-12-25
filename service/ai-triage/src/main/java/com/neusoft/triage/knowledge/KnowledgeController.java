package com.neusoft.triage.knowledge;

import com.neusoft.triage.knowledge.KnowledgeService.ArticleList;
import com.neusoft.triage.knowledge.KnowledgeService.DraftInput;
import com.neusoft.triage.knowledge.KnowledgeService.FeedbackInput;
import com.neusoft.triage.knowledge.KnowledgeService.FeedbackList;
import com.neusoft.triage.knowledge.KnowledgeService.ManagedArticle;
import com.neusoft.triage.knowledge.KnowledgeService.PublishedArticle;
import com.neusoft.triage.knowledge.KnowledgeService.Recorded;
import com.neusoft.triage.knowledge.KnowledgeService.VersionInput;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RestController;

@RestController
class KnowledgeController {
    private static final String PATIENT_PATH = "/v1/ai-triage/knowledge";
    private static final String ADMIN_PATH = "/v1/admin/knowledge";
    private static final String PATIENT_ID = "X-Patient-ID";
    private static final String ADMIN_ID = "X-Schedule-Admin-ID";

    private final KnowledgeService knowledge;

    KnowledgeController(KnowledgeService knowledge) {
        this.knowledge = knowledge;
    }

    @GetMapping(PATIENT_PATH)
    ArticleList<PublishedArticle> published(@RequestHeader(PATIENT_ID) String patient,
            @RequestParam(name = "q", required = false) String query,
            @RequestParam(name = "category", required = false) String category) {
        return knowledge.published(patient, query, category);
    }

    @PostMapping(PATIENT_PATH + "/{id}/feedback")
    Recorded feedback(@RequestHeader(PATIENT_ID) String patient, @PathVariable("id") String id,
            @RequestBody FeedbackInput feedback) {
        return knowledge.feedback(patient, id, feedback);
    }

    @GetMapping(ADMIN_PATH)
    ArticleList<ManagedArticle> managed(@RequestHeader(ADMIN_ID) String admin) {
        return knowledge.managed();
    }

    @GetMapping(ADMIN_PATH + "/{id}/feedback")
    FeedbackList feedbackForArticle(@RequestHeader(ADMIN_ID) String admin, @PathVariable("id") String id) {
        return knowledge.feedbackForArticle(id);
    }

    @PostMapping(ADMIN_PATH)
    ManagedArticle create(@RequestHeader(ADMIN_ID) String admin, @RequestBody DraftInput input) {
        return knowledge.create(admin, input);
    }

    @PutMapping(ADMIN_PATH + "/{id}/draft")
    ManagedArticle edit(@RequestHeader(ADMIN_ID) String admin, @PathVariable("id") String id,
            @RequestBody DraftInput input) {
        return knowledge.edit(admin, id, input);
    }

    @PostMapping(ADMIN_PATH + "/{id}/publish")
    ManagedArticle publish(@RequestHeader(ADMIN_ID) String admin, @PathVariable("id") String id,
            @RequestBody VersionInput input) {
        return knowledge.publish(admin, id, input.version());
    }
}
