package com.neusoft.triage.knowledge;

import com.neusoft.triage.knowledge.MedicineKnowledgeService.ArticleList;
import com.neusoft.triage.knowledge.MedicineKnowledgeService.DraftInput;
import com.neusoft.triage.knowledge.MedicineKnowledgeService.ManagedMedicine;
import com.neusoft.triage.knowledge.MedicineKnowledgeService.PublishedMedicine;
import com.neusoft.triage.knowledge.MedicineKnowledgeService.Status;
import com.neusoft.triage.knowledge.MedicineKnowledgeService.VersionInput;
import com.neusoft.triage.knowledge.MedicineQuestionService.QuestionInput;
import com.neusoft.triage.knowledge.MedicineQuestionService.Reply;
import com.neusoft.triage.knowledge.MedicineQuestionService;
import org.springframework.web.bind.annotation.GetMapping;
import org.springframework.web.bind.annotation.PathVariable;
import org.springframework.web.bind.annotation.PostMapping;
import org.springframework.web.bind.annotation.PutMapping;
import org.springframework.web.bind.annotation.RequestBody;
import org.springframework.web.bind.annotation.RequestHeader;
import org.springframework.web.bind.annotation.RequestParam;
import org.springframework.web.bind.annotation.RequestPart;
import org.springframework.web.bind.annotation.RestController;
import org.springframework.web.multipart.MultipartFile;

@RestController
class MedicineKnowledgeController {
    private static final String PATIENT_PATH = "/v1/ai-triage/medicines";
    private static final String ADMIN_PATH = "/v1/admin/medicine-knowledge";

    private final MedicineKnowledgeService medicines;
    private final MedicineQuestionService questions;

    MedicineKnowledgeController(MedicineKnowledgeService medicines, MedicineQuestionService questions) {
        this.medicines = medicines;
        this.questions = questions;
    }

    @GetMapping(PATIENT_PATH)
    ArticleList<PublishedMedicine> published(@RequestHeader("X-Patient-ID") String patient,
            @RequestParam(name = "q", required = false) String query) {
        return medicines.published(query);
    }

    @GetMapping(PATIENT_PATH + "/{id}")
    PublishedMedicine detail(@RequestHeader("X-Patient-ID") String patient, @PathVariable("id") String id) {
        return medicines.publishedById(id);
    }

    @PostMapping(PATIENT_PATH + "/questions")
    Reply ask(@RequestHeader("X-Patient-ID") String patient, @RequestBody QuestionInput input) {
        return questions.ask(input);
    }

    @GetMapping(ADMIN_PATH)
    ArticleList<ManagedMedicine> managed(@RequestHeader("X-Schedule-Admin-ID") String admin) {
        return medicines.managed(null);
    }

    @PostMapping(ADMIN_PATH)
    ManagedMedicine create(@RequestHeader("X-Schedule-Admin-ID") String admin, @RequestBody DraftInput input) {
        return medicines.create(admin, input);
    }

    @PutMapping(ADMIN_PATH + "/{id}/draft")
    ManagedMedicine edit(@RequestHeader("X-Schedule-Admin-ID") String admin, @PathVariable("id") String id,
            @RequestBody DraftInput input) {
        return medicines.edit(admin, id, input);
    }

    @PostMapping(ADMIN_PATH + "/{id}/publish")
    ManagedMedicine publish(@RequestHeader("X-Schedule-Admin-ID") String admin, @PathVariable("id") String id,
            @RequestBody VersionInput input) {
        return medicines.transition(admin, id, input.version(), Status.DRAFT, Status.PUBLISHED);
    }

    @PostMapping(path = ADMIN_PATH + "/import", consumes = "multipart/form-data")
    MedicineKnowledgeService.ImportResult importCsv(@RequestHeader("X-Schedule-Admin-ID") String admin,
            @RequestPart("file") MultipartFile file) throws java.io.IOException {
        if (file.isEmpty() || file.getSize() > 2 * 1024 * 1024) {
            throw new com.neusoft.triage.ApiException(40001, "CSV 文件不能为空且不能超过 2 MiB");
        }
        return medicines.importCsv(admin, new String(file.getBytes(), java.nio.charset.StandardCharsets.UTF_8));
    }
}
