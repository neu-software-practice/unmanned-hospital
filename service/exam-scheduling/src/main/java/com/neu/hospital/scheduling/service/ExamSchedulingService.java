package com.neu.hospital.scheduling.service;

import com.neu.hospital.scheduling.api.OptimizeRequest;
import com.neu.hospital.scheduling.api.PlanDtos;
import com.neu.hospital.scheduling.repository.SchedulingRepository;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.jdbc.core.JdbcTemplate;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.util.*;

@Service
public class ExamSchedulingService {
    private final SchedulingRepository repo;
    private final JdbcTemplate jdbc;
    private final int exactMaxTasks;
    private final int maxStates;
    private final boolean demoEnabled;

    @Autowired
    public ExamSchedulingService(SchedulingRepository repo, JdbcTemplate jdbc,
            @Value("${app.exact-search-max-tasks:8}") int exactMaxTasks,
            @Value("${app.exact-search-max-states:250000}") int maxStates,
            @Value("${app.demo-enabled:false}") boolean demoEnabled) {
        this.repo=repo; this.jdbc=jdbc; this.exactMaxTasks=exactMaxTasks; this.maxStates=maxStates;
        this.demoEnabled=demoEnabled;
    }

    public ExamSchedulingService(SchedulingRepository repo, JdbcTemplate jdbc, int exactMaxTasks, int maxStates) {
        this(repo, jdbc, exactMaxTasks, maxStates, false);
    }

    private record Candidate(SchedulingRepository.TaskRow task, String roomId, int serviceSeconds) {}
    private record Leg(Candidate candidate, long arrivalAtMs, int waitSeconds,
                       int serviceSeconds, double distanceM, double travelSeconds) {}
    private record Cost(double distanceM,double timeSeconds,String version) {}
    private static final class SearchBest {
        List<Leg> legs; double score=Double.POSITIVE_INFINITY; double wait,walk,exam;
        int states; boolean exhausted;
    }

    @Transactional
    public PlanDtos.Plan optimize(String patientId, OptimizeRequest request) {
        String start=request.current_location().trim();
        if (jdbc.queryForObject("SELECT COUNT(*) FROM ai_triage_navigation_locations WHERE location_id=?",Integer.class,start)==0)
            throw new IllegalArgumentException("current_location 不存在于导航场所表: "+start);
        List<SchedulingRepository.TaskRow> tasks=repo.pendingTasks(patientId,demoEnabled);
        if(tasks.isEmpty()) throw new IllegalStateException("当前患者没有待检查任务");

        List<List<Candidate>> options=new ArrayList<>();
        Set<String> roomIds=new HashSet<>();
        for(var task:tasks){
            List<Candidate> choices=repo.mappings(task.sourceSystem(),task.examItemId()).stream()
                    .map(m->new Candidate(task,m.locationId(),m.serviceSeconds())).collect(java.util.stream.Collectors.toCollection(ArrayList::new));
            if(choices.isEmpty()) throw new IllegalStateException("检查项目 "+task.examItemId()+" 没有可用的开放检查室映射");
            options.add(choices); choices.forEach(c->roomIds.add(c.roomId()));
        }
        Map<String,SchedulingRepository.RoomRow> rooms=repo.openRooms(roomIds);
        for(List<Candidate> choices:options) choices.removeIf(c->!rooms.containsKey(c.roomId()));
        if(options.stream().anyMatch(List::isEmpty)) throw new IllegalStateException("存在检查任务没有开放且可服务的检查室");

        String version=repo.latestCostVersion();
        Map<String,Cost> costCache=new HashMap<>();
        Map<String,List<SchedulingRepository.QueueRow>> queueCache=new HashMap<>();
        boolean demoOnly=tasks.stream().allMatch(task->ExamTaskSources.isDemo(task.sourceSystem()));
        for(String room:roomIds) queueCache.put(room,repo.queue(room,demoOnly));
        List<OptimizeRequest.Precedence> precedence=request.hard_precedence()==null?List.of():request.hard_precedence();
        validatePrecedence(precedence,tasks);
        SearchBest best=new SearchBest();
        if(tasks.size()<=exactMaxTasks){
            boolean[] used=new boolean[tasks.size()];
            dfs(start,System.currentTimeMillis(),0,0,0,new ArrayList<>(),used,options,precedence,rooms,queueCache,costCache,version,request,best);
        }
        if(best.legs==null || best.exhausted || tasks.size()>exactMaxTasks){
            best=greedy(start,System.currentTimeMillis(),options,precedence,rooms,queueCache,costCache,version,request);
        }
        if(best.legs==null) throw new IllegalStateException("当前检查任务在导航图或先后约束下不存在可行顺序");

        Optional<SchedulingRepository.PlanHeader> active=repo.activePlan(patientId);
        String planId=active.map(SchedulingRepository.PlanHeader::planId).orElse("PLAN_"+UUID.randomUUID().toString().replace("-",""));
        int revision=active.map(a->a.revision()+1).orElse(1);
        long generated=System.currentTimeMillis();
        repo.supersedeActive(patientId);
        repo.insertPlan(planId,revision,patientId,start,version,generated);
        int order=1;
        for(Leg leg:best.legs){
            repo.insertPlanItem(planId,revision,order++,leg.candidate().task().taskId(),leg.candidate().roomId(),leg.arrivalAtMs(),leg.waitSeconds());
        }
        return new PlanDtos.Plan(planId,revision,patientId,start,version,"ACTIVE",generated,
                best.wait,best.walk,best.exam,best.score,toDtos(best.legs));
    }

    private void dfs(String current,long clock,double waitTotal,double walkTotal,double examTotal,
                     List<Leg> legs,boolean[] used,List<List<Candidate>> options,
                     List<OptimizeRequest.Precedence> precedence,Map<String,SchedulingRepository.RoomRow> rooms,
                     Map<String,List<SchedulingRepository.QueueRow>> queues,Map<String,Cost> costs,String version,
                     OptimizeRequest req,SearchBest best){
        if(best.exhausted)return;
        if(++best.states>maxStates){best.exhausted=true;return;}
        if(legs.size()==used.length){
            double score=req.alpha()*waitTotal+req.beta()*walkTotal+req.gamma()*examTotal;
            if(score<best.score){best.score=score;best.wait=waitTotal;best.walk=walkTotal;best.exam=examTotal;best.legs=List.copyOf(legs);} return;
        }
        List<Candidate> next=new ArrayList<>();
        for(int i=0;i<used.length;i++) if(!used[i] && isReady(options.get(i).get(0).task().taskId(),used,options,precedence)) next.addAll(options.get(i));
        next.sort(Comparator.comparing((Candidate c)->c.task().taskId()).thenComparing(Candidate::roomId));
        for(Candidate c:next){
            int index=indexOfTask(c.task().taskId(),options);
            if(index<0 || used[index])continue;
            Cost legCost=getCost(current,c.roomId(),costs,version);
            if(legCost==null)continue;
            long arrival=clock+Math.round(legCost.timeSeconds()*1000.0);
            int wait=estimateWait(c.roomId(),arrival,rooms.get(c.roomId()).capacity(),queues.get(c.roomId()));
            long finish=arrival+(long)wait*1000L+(long)c.serviceSeconds()*1000L;
            Leg leg=new Leg(c,arrival,wait,c.serviceSeconds(),legCost.distanceM(),legCost.timeSeconds());
            used[index]=true; legs.add(leg);
            dfs(c.roomId(),finish,waitTotal+wait,walkTotal+legCost.timeSeconds(),examTotal+c.serviceSeconds(),
                    legs,used,options,precedence,rooms,queues,costs,version,req,best);
            legs.remove(legs.size()-1);used[index]=false;
            if(best.exhausted)return;
        }
    }

    private SearchBest greedy(String start,long now,List<List<Candidate>> options,List<OptimizeRequest.Precedence> precedence,
            Map<String,SchedulingRepository.RoomRow> rooms,Map<String,List<SchedulingRepository.QueueRow>> queues,
            Map<String,Cost> costs,String version,OptimizeRequest req){
        SearchBest out=new SearchBest();out.legs=new ArrayList<>();
        Set<String> done=new HashSet<>();String current=start;long clock=now;
        while(done.size()<options.size()){
            Candidate chosen=null;Leg chosenLeg=null;double bestScore=Double.POSITIVE_INFINITY;
            for(List<Candidate> group:options){
                String taskId=group.get(0).task().taskId();if(done.contains(taskId)||!isReadyTask(taskId,done,precedence))continue;
                for(Candidate c:group){
                    Cost cost=getCost(current,c.roomId(),costs,version);if(cost==null)continue;
                    long arrival=clock+Math.round(cost.timeSeconds()*1000);
                    int wait=estimateWait(c.roomId(),arrival,rooms.get(c.roomId()).capacity(),queues.get(c.roomId()));
                    double score=req.alpha()*wait+req.beta()*cost.timeSeconds()+req.gamma()*c.serviceSeconds();
                    if(score<bestScore){bestScore=score;chosen=c;chosenLeg=new Leg(c,arrival,wait,c.serviceSeconds(),cost.distanceM(),cost.timeSeconds());}
                }
            }
            if(chosen==null){out.legs=null;return out;}
            out.legs.add(chosenLeg);done.add(chosen.task().taskId());
            out.wait+=chosenLeg.waitSeconds();out.walk+=chosenLeg.travelSeconds();out.exam+=chosenLeg.serviceSeconds();
            clock=chosenLeg.arrivalAtMs()+(long)(chosenLeg.waitSeconds()+chosenLeg.serviceSeconds())*1000L;
            current=chosen.roomId();
        }
        out.score=req.alpha()*out.wait+req.beta()*out.walk+req.gamma()*out.exam;
        return out;
    }

    private Cost getCost(String from,String to,Map<String,Cost> cache,String version){
        if(from.equals(to))return new Cost(0,0,version);
        String key=from+"\u0000"+to;
        if(!cache.containsKey(key)){
            var c=repo.cost(from,to);
            cache.put(key,c==null?null:new Cost(c.distanceM(),c.timeS(),c.version()));
        }
        Cost c=cache.get(key);
        if(c!=null&&!version.equals(c.version())) throw new IllegalStateException("导航成本版本不一致，请先发布完整成本快照");
        return c;
    }

    private int estimateWait(String room,long arrivalMs,int capacity,List<SchedulingRepository.QueueRow> rows){
        long now=System.currentTimeMillis();long[] available=new long[Math.max(1,capacity)];Arrays.fill(available,now);
        List<SchedulingRepository.QueueRow> active=rows.stream().filter(q->"IN_SERVICE".equals(q.status())).toList();
        List<SchedulingRepository.QueueRow> waiting=rows.stream().filter(q->"WAITING".equals(q.status()))
                .sorted(Comparator.comparingInt(SchedulingRepository.QueueRow::priority).reversed()
                        .thenComparingLong(SchedulingRepository.QueueRow::joinedAtMs).thenComparing(SchedulingRepository.QueueRow::taskId)).toList();
        for(var q:active){if(q.serviceSeconds()==null)throw new IllegalStateException("队列任务缺少检查项目-检查室服务时长映射: "+q.taskId());int slot=earliest(available);long end=q.serviceStartedAtMs()==null?now:q.serviceStartedAtMs()+(long)q.serviceSeconds()*1000L;available[slot]=Math.max(now,end);}
        for(var q:waiting){if(q.serviceSeconds()==null)throw new IllegalStateException("队列任务缺少检查项目-检查室服务时长映射: "+q.taskId());int slot=earliest(available);long start=Math.max(now,available[slot]);available[slot]=start+(long)q.serviceSeconds()*1000L;}
        long first=Arrays.stream(available).min().orElse(now);
        return (int)Math.max(0,Math.ceil((first-arrivalMs)/1000.0));
    }
    private int earliest(long[] a){int ix=0;for(int i=1;i<a.length;i++)if(a[i]<a[ix])ix=i;return ix;}
    private int indexOfTask(String id,List<List<Candidate>> options){for(int i=0;i<options.size();i++)if(options.get(i).get(0).task().taskId().equals(id))return i;return -1;}
    private boolean isReady(String taskId,boolean[] used,List<List<Candidate>> options,List<OptimizeRequest.Precedence> p){
        Set<String> done=new HashSet<>();for(int i=0;i<used.length;i++)if(used[i])done.add(options.get(i).get(0).task().taskId());return isReadyTask(taskId,done,p);
    }
    private boolean isReadyTask(String taskId,Set<String> done,List<OptimizeRequest.Precedence> p){return p.stream().filter(x->x.after_task_id().equals(taskId)).allMatch(x->done.contains(x.before_task_id()));}
    private void validatePrecedence(List<OptimizeRequest.Precedence> p,List<SchedulingRepository.TaskRow> tasks){
        Set<String> ids=new HashSet<>();tasks.forEach(t->ids.add(t.taskId()));
        for(var x:p){if(!ids.contains(x.before_task_id())||!ids.contains(x.after_task_id()))throw new IllegalArgumentException("hard_precedence 中包含非本患者待检任务");if(x.before_task_id().equals(x.after_task_id()))throw new IllegalArgumentException("任务不能依赖自身");}
        Map<String,Integer> degree=new HashMap<>();Map<String,List<String>> graph=new HashMap<>();ids.forEach(id->degree.put(id,0));
        for(var x:p){graph.computeIfAbsent(x.before_task_id(),k->new ArrayList<>()).add(x.after_task_id());degree.merge(x.after_task_id(),1,Integer::sum);}
        Deque<String> q=new ArrayDeque<>();degree.forEach((k,v)->{if(v==0)q.add(k);});int seen=0;
        while(!q.isEmpty()){String n=q.remove();seen++;for(String v:graph.getOrDefault(n,List.of()))if(degree.merge(v,-1,Integer::sum)==0)q.add(v);}
        if(seen!=ids.size())throw new IllegalArgumentException("hard_precedence 存在循环依赖");
    }
    private List<PlanDtos.PlanItem> toDtos(List<Leg> legs){List<PlanDtos.PlanItem> out=new ArrayList<>();int n=1;for(Leg l:legs)out.add(new PlanDtos.PlanItem(n++,l.candidate().task().taskId(),l.candidate().task().examItemId(),l.candidate().roomId(),l.arrivalAtMs(),l.waitSeconds(),l.serviceSeconds(),l.distanceM(),l.travelSeconds(),null));return out;}

    @Transactional(readOnly=true)
    public PlanDtos.Plan getActivePlan(String patientId,String planId){
        List<Map<String,Object>> h=jdbc.queryForList("SELECT plan_id,revision,patient_id,start_location_id,navigation_cost_version,status,generated_at_ms FROM ai_triage_exam_plans WHERE patient_id=? AND status='ACTIVE' AND (? IS NULL OR plan_id=?)",patientId,planId,planId);
        if(h.isEmpty())throw new NoSuchElementException("没有找到患者当前有效的检查方案");
        Map<String,Object> row=h.get(0);String id=(String)row.get("plan_id");int rev=((Number)row.get("revision")).intValue();
        List<PlanDtos.PlanItem> items=new ArrayList<>();double wait=0,exam=0;
        var storedItems=repo.planItems(id,rev,demoEnabled);
        if(storedItems.isEmpty()) throw new NoSuchElementException("没有找到患者当前可见的检查方案");
        for(Map<String,Object> x:storedItems){int w=((Number)x.get("estimated_wait_s")).intValue();int s=x.get("estimated_service_s")==null?0:((Number)x.get("estimated_service_s")).intValue();wait+=w;exam+=s;
            items.add(new PlanDtos.PlanItem(((Number)x.get("order_index")).intValue(),(String)x.get("task_id"),(String)x.get("exam_item_id"),(String)x.get("location_id"),((Number)x.get("estimated_arrival_at_ms")).longValue(),w,s,null,null,x.get("arrived_at_ms")==null?null:((Number)x.get("arrived_at_ms")).longValue()));}
        return new PlanDtos.Plan(id,rev,patientId,(String)row.get("start_location_id"),(String)row.get("navigation_cost_version"),(String)row.get("status"),((Number)row.get("generated_at_ms")).longValue(),wait,null,exam,null,items);
    }

    @Transactional
    public PlanDtos.Arrival markArrived(String patientId,String planId,int revision,String taskId){
        long now=System.currentTimeMillis();Long arrivedAt=repo.markArrived(planId,revision,patientId,taskId,now,demoEnabled);
        if(arrivedAt==null)throw new NoSuchElementException("方案、任务不存在，或方案已失效");
        return new PlanDtos.Arrival(taskId,arrivedAt);
    }
}
