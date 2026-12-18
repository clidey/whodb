---- MODULE CLIHostSelection ----
EXTENDS Integers

\* Two shells may inspect or prompt before either commits. Commit resolves the
\* selected account against the current settings under a single writer lock.
Hosts == {1, 2}
Shells == {1, 2}
VARIABLES saved, active, writer, action, target, expectedActive
vars == <<saved, active, writer, action, target, expectedActive>>

Init == /\ saved = Hosts /\ active = 1 /\ writer = 0
        /\ action = [c \in Shells |-> "idle"]
        /\ target = [c \in Shells |-> 0] /\ expectedActive = 1

Begin(c,h,op) == /\ action[c] = "idle" /\ h \in Hosts
                 /\ op \in {"login","bookmark"} \/ h \in saved
                 /\ target' = [target EXCEPT ![c] = h]
                 /\ action' = [action EXCEPT ![c] = op]
                 /\ UNCHANGED <<saved,active,writer,expectedActive>>

Acquire(c) == /\ writer = 0 /\ action[c] # "idle" /\ writer' = c
              /\ UNCHANGED <<saved,active,action,target,expectedActive>>

Commit(c) ==
    LET h == target[c] IN
    /\ writer = c
    /\ CASE action[c] = "remove" ->
          /\ saved' = saved \ {h} /\ active' = IF active=h THEN 0 ELSE active
          /\ expectedActive' = IF active=h THEN 0 ELSE active
       [] action[c] = "bookmark" ->
          \* Config.Save merges only edited fields with the current settings.
          /\ UNCHANGED <<saved,active,expectedActive>>
       [] action[c] = "switch" ->
          /\ saved' = saved /\ active' = IF h \in saved THEN h ELSE active
          /\ expectedActive' = IF h \in saved THEN h ELSE active
       [] action[c] = "login" ->
          /\ saved' = saved \cup {h} /\ active' \in {active,h}
          /\ expectedActive' = active'
    /\ action' = [action EXCEPT ![c] = "idle"] /\ writer' = 0
    /\ UNCHANGED target

InspectOrCancel(c) == /\ writer # c /\ action' = [action EXCEPT ![c]="idle"]
                      /\ UNCHANGED <<saved,active,writer,target,expectedActive>>

Next == \/ \E c \in Shells,h \in Hosts,op \in {"login","remove","switch","bookmark"}: Begin(c,h,op)
        \/ \E c \in Shells: Acquire(c) \/ Commit(c) \/ InspectOrCancel(c)

ActiveIsSaved == active \in saved \cup {0}
NoImplicitSwitch == active = expectedActive
====
