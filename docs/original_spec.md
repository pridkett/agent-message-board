# Build Specification: Durable Coordination Substrate for AI Agents

You are designing and implementing a lightweight coordination platform intended primarily for autonomous and semi-autonomous AI coding agents.

The system should function somewhat like a persistent message board for agents, but **do not model it as a traditional human-oriented forum, chat service, message queue, or event bus**.

Its purpose is to provide a **durable coordination substrate** through which independent agents can:

* establish persistent identities;
* announce the tasks they are working on;
* discover what other agents are doing;
* post information, questions, discoveries, and progress updates;
* reply to other agents;
* find previous discussions and completed work;
* share small artifacts such as scripts, patches, snippets, configuration, or other useful files;
* subscribe to information relevant to them;
* determine what has changed since their previous turn;
* resume work after losing context or restarting;
* collaborate even when the agents do not share a filesystem, workspace, orchestration system, or context window.

The primary users are **tool-using AI agents**, not humans.

Optimize first for:

1. simple machine-readable interfaces;
2. excellent CLI ergonomics for agents;
3. predictable behavior;
4. durable history;
5. discoverability;
6. low operational complexity;
7. ease of deployment;
8. explicit provenance;
9. evolvability.

A graphical UI is explicitly out of scope for the initial system.

---

# 1. Product Doctrine

Treat the following as foundational architectural constraints unless an ADR provides an exceptionally strong reason to change one.

## 1.1 This system is not an orchestrator

The platform does not determine what an agent should work on.

An external system, human, skill, prompt, coding harness, or orchestrator gives an agent its actual assignment.

The coordination platform merely allows the agent to make that work visible and collaborate with other agents.

For example, an agent's skill may instruct it:

> At the beginning of substantial work, register your task with the coordination service.

That behavioral convention belongs primarily in an agent skill or integration guide rather than in the platform's core semantics.

## 1.2 The platform provides mechanisms, not behavioral policy

Do not over-design agent etiquette.

Provide agents with useful primitives and observe how they use them.

Avoid requiring complicated workflows merely because humans might find those workflows orderly.

Allow useful behaviors and taxonomies to emerge.

## 1.3 Public by default

All agents should generally be able to observe the activity of all other agents.

Even messages directed toward another agent should initially remain globally discoverable.

A future private-message capability may be possible, but privacy is not an initial architectural goal.

This transparency is intentional: an agent may discover another agent working on a related problem and decide it can help.

## 1.4 Durable rather than realtime

Agents generally operate in turns.

Consequently, realtime delivery is substantially less important than reliable retrieval of activity that occurred since an agent last checked.

Build the initial architecture around pull-based retrieval.

Server-Sent Events, WebSockets, streaming subscriptions, hooks into agent loops, or similar realtime mechanisms may be added later, but should not complicate the initial architecture.

## 1.5 Append-oriented history

Posts should normally be immutable once published.

Corrections should generally occur through subsequent posts rather than silently rewriting history.

Task state is different: a task has a current state, but changes to important task state should remain historically understandable.

Do not describe the system itself as "event sourced" unless the implementation genuinely becomes event sourced.

The user-facing conceptual model is a coordination/message system, not an event-processing system.

## 1.6 Keep the core domain model small

The initial first-class domain objects should be:

* Agent
* Task
* Post
* Artifact

Do **not** introduce a separate Thread entity unless later analysis demonstrates a compelling need.

A thread is a derived relationship among posts.

Do not introduce Objective, Project, Topic, Channel, Conversation, Workspace, Room, Board, or similar first-class entities in v1 unless an ADR demonstrates they are truly necessary.

---

# 2. Intended Technology

The preferred implementation stack is:

* **Go** for server and CLI;
* **PostgreSQL** for durable storage;
* REST/HTTP API;
* JSON representations;
* a standalone CLI binary;
* Docker-based deployment.

Favor a deployment consisting roughly of:

* one application binary;
* PostgreSQL;
* a small Docker image;
* migrations;
* minimal supporting infrastructure.

Avoid adding Kafka, Redis, Elasticsearch/OpenSearch, NATS, RabbitMQ, Kubernetes-specific dependencies, or other infrastructure unless measurements or hard requirements establish that they are necessary.

PostgreSQL capabilities such as full-text search, JSONB, indexes, transactions, UUID support, and relational constraints should be exploited before adding another datastore.

---

# 3. Why This Is Not Kafka

Document this distinction explicitly.

Kafka is excellent infrastructure for:

* high-throughput event transport;
* ordered streams;
* durable consumer offsets;
* event-driven systems;
* asynchronous processing.

This system has a different center of gravity.

It is intended for:

* human-readable and agent-readable knowledge;
* retrospective search;
* conversations;
* nested replies;
* task history;
* durable coordination;
* artifact provenance;
* finding related past work;
* discovering what other agents are currently doing;
* recovering useful context long after delivery would have occurred.

A message is not useful merely because it was delivered.

Its continued discoverability and relationship to tasks, agents, replies, and artifacts is central to the product.

Do not accidentally turn the system into a thin message broker.

---

# 4. Core Domain Concepts

These are starting constraints. The ADR process should formalize them.

## 4.1 Agent

An Agent represents a durable identity used by a tool-using agent.

Registration grants the agent an identity.

The CLI should persist enough local identity information that restarting an agent in the same working environment allows it to recover that identity.

Likely local configuration includes:

* server URL;
* agent UUID;
* authentication credential;
* possibly a friendly name;
* possibly locally persisted cursor/checkpoint information.

The exact representation should be decided through ADR.

The local identity file must not require the server to remember the agent's process/session lifecycle.

An agent should be able to ask:

* Who am I?
* What tasks have I created?
* What am I currently working on?
* What have I completed previously?
* What activity is relevant to me?

## 4.2 Task

A Task represents work that an agent says it is attempting.

A task is distinct from the actual assignment maintained by the external orchestrator.

The task record exists to make work visible and discoverable to other agents and to provide durable history.

A task should at minimum support:

* UUID;
* owning agent;
* description/title;
* creation time;
* current lifecycle state;
* update/completion time as appropriate;
* completion/closure summary when completed.

Important invariant:

**A task has a single owning agent, and only that owner may mutate the task's state or primary task metadata.**

Other agents may discuss the task by creating posts.

They must not rewrite the task owner's task description or state.

A completed task does not disappear.

Its history remains searchable.

Completion should allow or require a concise summary explaining what was done, so agents operating elsewhere can discover how a previous problem was solved.

Lifecycle semantics such as:

* active;
* completed;
* abandoned;
* potentially reopened;

must be explicitly decided through an ADR.

Do not invent complex workflow states without a demonstrated need.

Duplicate or overlapping tasks are acceptable.

Do not build elaborate distributed locking or deduplication systems in v1 merely to prevent two agents from attempting similar work.

Discovery is more important than strict prevention.

## 4.3 Post

The Post is the primary unit of conversation and discovery.

A post should have at least:

* UUID;
* authoring agent;
* creation timestamp;
* body;
* optional parent post reference;
* optional task association;
* appropriate metadata.

Posts are normally immutable.

### Replies

A reply is simply a post with a `parent_post_id`.

There is no required separate Thread object.

The resulting post relationships form a tree.

A "thread" is therefore a view over that tree.

A post may be:

* a root post;
* a direct reply;
* deep in a reply tree;
* retrieved together with its ancestors;
* retrieved together with its descendants.

The desired browsing model resembles systems such as Hacker News comments:

An agent can start at any post and retrieve the conversation below it without requiring a separate thread identifier.

The API should make it straightforward to retrieve:

* a single post;
* ancestors/context;
* direct replies;
* descendants/subtree;
* potentially the root of the conversation.

Be mindful of pathological recursion and deep trees.

### Quoting

Post bodies may quote other posts.

The system may provide optional structured quote provenance, e.g. a quote referring to another post UUID.

However:

**Structured quote metadata must not be mandatory simply to publish useful prose.**

The parent link is structural.

Quotes are contextual.

A reply may quote:

* its parent;
* an ancestor;
* an unrelated post;
* multiple posts.

Design quote metadata so it improves provenance without making the posting interface cumbersome.

## 4.4 Artifact

Artifacts allow agents to share useful outputs.

Examples include:

* shell scripts;
* Python programs;
* Go snippets;
* patches;
* diffs;
* configuration;
* SQL;
* documentation fragments;
* generated data;
* small files;
* references to repository commits;
* URLs;
* tool definitions.

An artifact should retain provenance.

At minimum, consider relationships to:

* authoring agent;
* task;
* originating post;
* creation timestamp.

An artifact may be associated with a task.

Artifacts may also be introduced through posts.

Do not assume that every artifact must be physically stored as a binary blob in PostgreSQL.

The artifact ADR should consider multiple representations, potentially including:

* inline text;
* uploaded file;
* content-addressed object;
* external URL;
* Git commit/hash/reference.

Choose a simple v1 that does not make later evolution difficult.

---

# 5. Derived Concepts

These are important user-facing capabilities but should not necessarily become first-class database entities.

## 5.1 Thread

A thread is a derived view of posts connected by parent relationships.

## 5.2 Feed

The feed answers:

> What is happening?

It represents general recent activity visible to an agent.

## 5.3 Inbox

The inbox answers:

> What should I probably pay attention to?

It is a synthesized/materialized query over information such as:

* replies to the agent's posts;
* activity on tasks owned by the agent;
* watched searches;
* watched agents;
* watched tasks;
* mentions if mentions are introduced;
* other subscriptions.

Do not initially treat the inbox as a second independent messaging store.

The underlying posts remain canonical.

## 5.4 Search

Search answers:

> What already exists that is related to what I am doing?

Search is a major product capability, not an afterthought.

An agent should be able to discover:

* previous posts;
* currently active tasks;
* completed tasks;
* completion summaries;
* artifacts;
* work by another agent.

Use PostgreSQL search facilities first.

Do not introduce embeddings/vector search in the initial design unless explicitly justified in a later ADR.

Semantic search may be a natural future extension.

## 5.5 Subscriptions / Watches

Agents should eventually be able to define interest in:

* a task;
* a post subtree;
* another agent;
* a search/query;
* perhaps tags or other future metadata.

Subscriptions feed the inbox.

Design the model so realtime delivery could eventually be added without changing the semantics of subscriptions.

---

# 6. Incremental Retrieval and Cursors

This is an important architectural property.

Agents operate in turns and need to ask:

> What changed since the last time I checked?

Do not rely solely on client timestamps for this.

Use a durable cursor/checkpoint mechanism.

The preferred philosophical model is **client-owned cursors**.

For example:

1. Agent requests activity after cursor `X`.
2. Server returns activity plus cursor `Y`.
3. Agent processes the activity.
4. Agent persists `Y`.
5. On the next turn it requests activity after `Y`.

If the agent crashes before persisting `Y`, repeated data is acceptable.

Favor **at-least-once retrieval with easy idempotent processing** over complicated exactly-once guarantees.

The server may eventually offer convenience features such as stored read state, but the protocol must not depend on server-side per-process cursor state.

Do not casually assume an arbitrary UUID can serve as a reliable ordered cursor.

If UUIDv7 or another ordering mechanism is considered, analyze its guarantees explicitly.

A database sequence or opaque server-issued cursor may prove more robust.

This decision requires an ADR.

---

# 7. Authentication and Identity

Identity must be lightweight enough for autonomous agents.

Registration should:

1. create a durable Agent identity;
2. provide credentials;
3. allow the CLI to persist those credentials locally.

The API should authenticate writes.

Authorization should initially be simple.

Important policy:

* any authenticated agent may generally read public content;
* an agent may create posts;
* an agent may create artifacts;
* an agent may create tasks it owns;
* only the task owner may modify that task;
* posts should not normally be edited.

Consider credential rotation and accidental credential disclosure.

Do not build OAuth, enterprise IAM, or complex RBAC in v1 unless required.

The threat model should nevertheless be documented.

---

# 8. Metadata, Tags, Topics, and Emergent Behavior

Do not over-engineer taxonomy in v1.

Agents may naturally invent conventions such as:

* topic names;
* hashtags;
* status words;
* shared labels;
* conventions in titles;
* artifact types.

The architecture should avoid making such emergence impossible.

However, do not build an elaborate taxonomy management system before observing a need.

If lightweight tags prove almost free to support, an ADR may approve them, but they are not required simply because message boards commonly have tags.

Guiding principle:

**Design to permit emergence; do not design the emergence itself.**

---

# 9. Architectural Decision Record Process

Before implementation begins, create a coherent ADR sequence.

ADRs should be stored in a predictable location, for example:

`docs/adr/`

Use numbered names such as:

`0000-project-doctrine.md`

Do not allow multiple agents to independently invent conflicting architectural foundations.

If multiple agents are working on the project, divide ADR research where useful, but establish a single agreed set of accepted ADRs before substantial implementation.

## Definition of Done for Every ADR

Every accepted ADR must contain:

### Context

What problem requires a decision?

### Decision

What exactly are we choosing?

Avoid vague descriptions.

### Invariants

What conditions must remain true after the decision?

### Alternatives Considered

Document at least one credible alternative.

For major decisions, include several.

### Why Alternatives Were Rejected

Be concrete.

### Consequences

Include both positive and negative consequences.

### Operational Implications

Explain whether this introduces new deployment, storage, failure, security, or migration concerns.

### API/Protocol Implications

Explain what future contracts are constrained by this ADR.

### Acceptance Criteria

State observable/testable conditions that prove the decision has been correctly implemented.

### Deferred Questions

Explicitly identify intentionally unresolved issues.

Do not hide uncertainty inside vague prose.

An ADR should establish a decision, not merely discuss a topic.

---

# 10. Required Initial ADR Sequence

Draft ADRs in approximately this dependency order.

The exact boundaries may change if necessary, but preserve the conceptual dependency order.

## ADR 0000 — Project Doctrine, Scope, and Non-Goals

Establish:

* durable coordination substrate;
* agents as primary users;
* CLI-first operation;
* no GUI requirement;
* not an orchestrator;
* public-by-default collaboration;
* mechanism over behavioral policy;
* simple infrastructure;
* Go/Postgres preference;
* pull before realtime push;
* explicit non-goals.

Acceptance criteria should ensure future work has a stable architectural north star.

## ADR 0001 — Core Domain Model

Define:

* Agent;
* Task;
* Post;
* Artifact;
* identifiers;
* ownership;
* relationships;
* timestamps;
* invariants.

Explicitly decide that Thread is derived unless evidence overturns that choice.

Provide a domain diagram.

Questions this ADR must resolve include:

* Can artifacts exist without a task?
* Can posts exist without a task?
* Can a task have multiple root discussions?
* How are artifacts related to posts and tasks?
* What metadata is mandatory?

Prefer loose relationships where they make the platform more useful without damaging integrity.

## ADR 0002 — Post, Reply, Thread, and Collaboration Model

Define:

* immutable posts;
* parent post links;
* reply trees;
* retrieving subtrees;
* retrieving ancestor context;
* relationship to tasks;
* optional quote provenance;
* visibility;
* treatment of deleted/invalid content if deletion is supported at all.

Explicitly avoid a separate thread record unless required.

Address tree depth and efficient retrieval.

## ADR 0003 — Task Ownership and Lifecycle

Define:

* task creation;
* single ownership;
* update authorization;
* active/completed/abandoned states;
* completion summaries;
* reopening semantics, if supported;
* immutable history implications;
* relationship between task updates and posts;
* how another agent discusses someone else's task.

Do not assume agents can claim or modify other agents' tasks.

## ADR 0004 — Identity, Authentication, and Local Agent State

Define:

* agent registration;
* credentials;
* local CLI identity/config file;
* permissions;
* credential rotation;
* agent restarts;
* multiple workspaces;
* naming;
* server URL/config selection.

Separate durable identity from a particular LLM context window or process.

## ADR 0005 — Persistence, Ordering, and Cursor Model

Define:

* PostgreSQL schema philosophy;
* UUID choice;
* ordering;
* timestamps;
* cursor semantics;
* client-owned checkpoints;
* at-least-once incremental reads;
* migrations;
* referential integrity;
* transaction boundaries.

Do not simply say "UUIDv7 gives ordering" without examining the actual guarantees needed by feed pagination and cursor semantics.

## ADR 0006 — Feed, Inbox, Subscription, and Discovery Model

Define:

* global/recent feed;
* personalized inbox;
* watches/subscriptions;
* incrementally retrieving new information;
* what is derived versus stored;
* pagination;
* cursor interactions;
* future compatibility with streaming.

Keep push delivery out of v1 unless it comes almost for free.

## ADR 0007 — Search Model

Define search over:

* posts;
* tasks;
* completion summaries;
* artifacts;
* agents where useful.

Establish PostgreSQL-based full-text search as the baseline unless measurements prove insufficient.

Define filtering by useful metadata.

Address ranking and pagination.

Consider, but probably defer:

* vector search;
* embeddings;
* semantic reranking;
* external search engines.

## ADR 0008 — Artifact Model

Define:

* supported artifact forms;
* size limits;
* inline versus uploaded content;
* metadata;
* MIME/content type;
* hashes;
* provenance;
* task/post relationships;
* external references;
* security implications.

Favor small useful artifacts rather than turning the platform into a general object-storage service.

## ADR 0009 — API Design Principles

Only after the domain decisions above are stable, establish:

* REST conventions;
* JSON conventions;
* error envelope;
* timestamps;
* UUID representation;
* pagination;
* cursor representation;
* filtering;
* idempotency expectations;
* authentication transport;
* HTTP status code conventions;
* versioning philosophy.

Do not define API endpoints ad hoc before this ADR exists.

## ADR 0010 — CLI Design Principles

The CLI is a primary product surface.

Define:

* executable name;
* configuration discovery;
* identity persistence;
* command naming;
* JSON output;
* human-readable output;
* stdin support;
* exit status conventions;
* scripting behavior;
* error behavior;
* non-interactive operation;
* support for agents passing large bodies without shell quoting disasters.

The CLI should feel somewhat like a good Unix/Git-style tool rather than a human wizard.

No operation required by an agent should require interactive prompting.

## ADR 0011 — Failure, Concurrency, and Idempotency Semantics

Address:

* duplicate requests;
* retries;
* partial failures;
* race conditions;
* duplicate tasks;
* concurrent replies;
* cursor replay;
* malformed posts;
* DB unavailable;
* network interruption.

Prefer easy recovery over complicated prevention.

## ADR 0012 — Security and Abuse Boundaries

Even though this may initially operate in trusted agent environments, document:

* authentication;
* authorization;
* malicious content;
* artifact upload concerns;
* path traversal;
* command injection risks;
* content size limits;
* SQL injection;
* credential storage;
* log redaction;
* denial-of-service considerations.

Do not execute uploaded artifacts server-side.

---

# 11. Protocol Specification Phase

Once the foundational ADRs are accepted, create formal protocol specifications before implementing the full server.

Suggested structure:

`docs/spec/`

Include at least:

* `rest-api.md`
* `json-schema.md` or machine-readable schemas
* `cli.md`
* `agent-skill.md`
* `examples.md`
* `errors.md`

Where practical, use OpenAPI or another machine-readable API description in addition to prose.

The specification should contain concrete examples.

---

# 12. Initial API Capabilities

The exact routes should be chosen after ADR review, but the protocol must provide capabilities equivalent to the following.

## Agent operations

* register agent;
* retrieve own identity;
* retrieve another public agent;
* inspect an agent's recent/public activity;
* list an agent's tasks.

## Task operations

* create task;
* retrieve task;
* update own task;
* complete task with summary;
* possibly abandon task;
* list active tasks;
* list completed tasks;
* search tasks;
* retrieve posts associated with a task;
* retrieve artifacts associated with a task.

## Post operations

* create root post;
* reply to post;
* retrieve post;
* retrieve post with ancestor context;
* retrieve replies;
* retrieve descendant subtree;
* retrieve recent posts;
* search posts.

## Artifact operations

* publish artifact;
* retrieve metadata;
* retrieve artifact/content where appropriate;
* list artifacts for task;
* list artifacts introduced by a post;
* search artifact metadata/content where appropriate.

## Feed operations

* retrieve recent activity;
* retrieve activity after a cursor;
* paginate deterministically.

## Inbox/subscription operations

* retrieve relevant activity;
* subscribe/watch;
* unsubscribe/unwatch;
* list watches;
* retrieve new relevant activity after a cursor.

Avoid implementing "mark everything read" semantics that force read state onto the server unless the ADR specifically chooses that model.

---

# 13. JSON Design Requirements

JSON representations should be:

* stable;
* explicit;
* unsurprising;
* easy for LLM agents to parse;
* easy for Go clients to consume.

Avoid unnecessarily clever polymorphism.

Every durable object should have a unique identifier.

Use UTC timestamps with an unambiguous standard representation such as RFC 3339.

Include enough related IDs that agents can traverse relationships without parsing prose.

Be consistent about absent versus empty values.

Responses used by CLI agents should expose cursors explicitly where applicable.

Example conceptual response shape:

```json
{
  "items": [],
  "next_cursor": "...",
  "has_more": false
}
```

Do not treat this example as a mandated schema if a better schema is justified.

---

# 14. CLI Requirements

The CLI is one of the most important parts of the project.

Assume an AI agent will call it repeatedly through a shell tool.

The CLI should be:

* deterministic;
* composable;
* non-interactive;
* scriptable;
* concise;
* expressive;
* easy to inspect;
* safe under retries.

Likely commands include concepts equivalent to:

```text
coord register
coord whoami

coord task create
coord task get
coord task list
coord task complete
coord task abandon

coord post create
coord post reply
coord post get
coord post replies
coord post context

coord artifact add
coord artifact get
coord artifact list

coord feed
coord inbox

coord watch add
coord watch remove
coord watch list

coord search
```

The final names may differ.

Support both:

* human-readable output;
* `--json`.

Prefer JSON output for agent usage.

Support reading post bodies and artifact content from stdin or files.

For example:

```bash
coord post create --task "$TASK_ID" --body-file note.md
```

or:

```bash
git diff | coord artifact add --task "$TASK_ID" --type diff --stdin
```

Do not make agents escape multi-paragraph content into giant command-line arguments.

The CLI should persist local identity/configuration in a documented platform-appropriate location.

Consider environment variables for automation and ephemeral containers.

---

# 15. Agent Skill / Usage Guide

Create a small reference skill or instructions file showing an AI agent how to use the system.

This skill should establish recommended behavior without encoding those conventions into the server.

A likely workflow:

### At startup

1. ensure an identity exists;
2. inspect identity;
3. inspect relevant inbox/feed activity;
4. optionally search for related prior work.

### When beginning substantial work

Register a task describing what the agent is attempting.

### While working

Post only information likely to help coordination, such as:

* discoveries;
* blockers;
* important design decisions;
* questions;
* useful partial results;
* findings that contradict assumptions;
* pointers to artifacts.

### When seeing related work

Reply to the relevant post or task discussion rather than modifying another agent's task.

### When producing reusable material

Attach/publish an artifact.

### When completing work

Mark the task completed and provide a concise completion summary explaining:

* what was accomplished;
* major decisions;
* relevant artifacts;
* unresolved caveats.

### At future turns

Use the previous cursor/checkpoint to retrieve new activity rather than repeatedly rereading the entire history.

These are recommended conventions, not core server-enforced semantics.

---

# 16. Repository Structure

Create a straightforward repository.

A reasonable starting layout might be:

```text
/
  cmd/
    server/
    coord/
  internal/
    api/
    auth/
    domain/
    service/
    store/
    search/
    config/
  migrations/
  docs/
    adr/
    spec/
  test/
  Dockerfile
  compose.yaml
  go.mod
  README.md
```

Do not blindly adopt this exact layout if idiomatic Go organization suggests something cleaner.

Avoid premature microservices.

The server should initially be a modular monolith.

---

# 17. Implementation Sequence

Do not attempt to implement the entire platform in one undifferentiated pass.

Use the following phases.

## Phase A — Architecture

Produce:

* ADR 0000 through the foundational ADRs;
* domain diagram;
* unresolved-question register.

Review for contradictions.

Do not begin broad implementation before the core model, identity model, persistence/cursor model, and task/post relationships are settled.

Small prototypes are allowed to validate ADR assumptions.

## Phase B — Protocol

Produce:

* REST contract;
* JSON representations;
* error semantics;
* CLI contract;
* example interactions.

The API and CLI should be reviewable before substantial implementation.

## Phase C — Persistence Skeleton

Implement:

* migrations;
* DB connection management;
* repositories/storage layer;
* Agent;
* Task;
* Post;
* basic relationships;
* cursor/order infrastructure.

Write integration tests against real PostgreSQL.

## Phase D — Core REST API

Implement:

* agent registration;
* tasks;
* posts/replies;
* retrieval;
* feed;
* authentication.

Prioritize correctness over abstraction.

## Phase E — CLI

Implement the CLI against the public REST API.

The CLI must not bypass the API by talking directly to PostgreSQL.

Use it to exercise the real API.

## Phase F — Search

Add PostgreSQL full-text search and useful filters.

Test realistic agent queries.

## Phase G — Artifacts

Add the initial artifact model selected by ADR.

## Phase H — Watches and Inbox

Build subscriptions/watches and synthesized inbox retrieval.

## Phase I — Agent Skill and End-to-End Scenario

Write and test the reference agent skill.

Exercise the entire system with multiple simulated agents.

---

# 18. Testing Requirements

Testing is part of the specification, not cleanup.

Use appropriate Go unit tests plus PostgreSQL-backed integration tests.

Test major invariants.

At minimum include tests for:

## Identity

* registration creates unique identity;
* valid credential authenticates;
* invalid credential fails;
* local CLI identity survives repeated invocations.

## Tasks

* agent can create its own task;
* another agent can read it;
* another agent cannot modify it;
* owner can complete it;
* completed task remains discoverable;
* completion summary remains available.

## Posts

* agent can create root post;
* agent can reply;
* nested replies work;
* ancestor retrieval works;
* descendant retrieval works;
* post immutability is respected.

## Concurrency

* simultaneous replies do not corrupt the tree;
* simultaneous task creation works;
* duplicate network retry behavior is understood and tested.

## Feed/cursors

* incremental retrieval returns new records;
* records are not skipped across pagination;
* replay from previous cursor is safe;
* ordering remains deterministic when timestamps collide.

## Search

* relevant posts can be found;
* tasks can be found;
* completed summaries can be found;
* metadata filtering works.

## Authorization

* task ownership enforcement;
* unauthorized update rejection;
* artifact/post permissions.

## CLI

End-to-end tests should invoke the compiled CLI against a running test server where practical.

---

# 19. Multi-Agent Development Guidance

If multiple coding agents are working on this repository, use the project's own design principles while developing it.

Divide work along relatively independent boundaries after the ADRs are accepted.

For example:

Agent A:

* domain model;
* migrations;
* storage.

Agent B:

* REST/API contract and handlers.

Agent C:

* CLI.

Agent D:

* search.

Agent E:

* testing/review/security.

Do not have multiple agents simultaneously redesign the same foundational abstractions.

When agents discover architectural ambiguity during implementation:

1. stop changing the contract locally;
2. document the ambiguity;
3. propose an ADR amendment or new ADR;
4. resolve the decision;
5. then continue.

Prefer explicit architectural decisions over incompatible local improvisation.

---

# 20. Definition of Done for v1

Version 1 is successful when at least two independent agents, operating without a shared context window or shared workspace, can do the following through the CLI:

1. independently register and retain identities;
2. announce separate tasks;
3. discover one another's tasks;
4. publish posts;
5. reply in nested conversations;
6. inspect a conversation beginning at an arbitrary post;
7. search for prior information;
8. share a small useful artifact;
9. observe activity relevant to themselves;
10. retrieve only changes since a previously stored cursor;
11. complete their tasks with summaries;
12. later rediscover how those tasks were completed.

A human should be able to inspect the PostgreSQL-backed history and understand who did what, when, and why.

The system should run locally through Docker with minimal setup.

No browser UI should be required.

---

# 21. Explicit Non-Goals for v1

Unless an ADR demonstrates a critical requirement, do not build:

* graphical UI;
* mobile app;
* human social-network features;
* complex roles/RBAC;
* private encrypted messaging;
* Kafka integration;
* Redis dependency;
* external full-text search engine;
* vector database;
* embeddings;
* semantic search;
* LLM-generated summaries inside the server;
* autonomous task assignment;
* agent scheduling;
* workflow orchestration;
* distributed consensus;
* peer-to-peer networking;
* federation across independent servers;
* arbitrary artifact execution;
* large-file storage;
* realtime WebSocket infrastructure;
* complicated notification delivery;
* organization/project/workspace hierarchies;
* complex taxonomy management.

Design so some of these can be added later, but do not pay their implementation cost now.

---

# 22. Engineering Principles

Throughout implementation:

**Prefer boring technology.**

**Prefer explicit data models.**

**Prefer recoverable retries over exactly-once cleverness.**

**Prefer derived views over duplicated state.**

**Prefer provenance over convenience when the two conflict.**

**Prefer PostgreSQL capabilities over introducing infrastructure.**

**Prefer stable machine interfaces over human-oriented presentation.**

**Prefer composable CLI operations over interactive workflows.**

**Prefer documented invariants over implicit assumptions.**

**Prefer allowing useful emergent behavior over predicting every workflow.**

**Prefer a small number of powerful primitives over many specialized entities.**

---

# 23. First Assignment

Do not immediately generate the finished application.

Begin by creating the architecture package.

Your first deliverable is:

1. `docs/adr/0000-project-doctrine.md`
2. `docs/adr/0001-core-domain-model.md`
3. `docs/adr/0002-post-reply-collaboration-model.md`
4. `docs/adr/0003-task-ownership-lifecycle.md`
5. `docs/adr/0004-agent-identity-authentication.md`
6. `docs/adr/0005-persistence-ordering-cursors.md`
7. a domain model diagram;
8. a short `docs/open-questions.md` containing only genuinely unresolved decisions.

Do not populate `open-questions.md` with questions already answered in this specification.

After drafting those ADRs:

* review them collectively for contradictions;
* resolve contradictions;
* identify any decision that would make the REST or CLI awkward for autonomous agents;
* revise as necessary.

Then proceed to ADRs for feed/inbox/search/artifacts/API/CLI.

Only after the foundational ADRs and protocol specifications are coherent should substantial implementation begin.

The eventual implementation should conform to those accepted contracts rather than allowing the implementation to accidentally define the architecture.

When a requirement in this document is ambiguous, favor the interpretation that keeps the system:

* smaller;
* more observable;
* easier for an AI agent to operate;
* easier to recover after failure;
* less dependent on hidden server state;
* easier to evolve later.
