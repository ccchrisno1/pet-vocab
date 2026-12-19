export namespace scheduler {
	
	export class Config {
	    enabled: boolean;
	    intervalMin: number;
	    activeStart: number;
	    activeEnd: number;
	    dailyMax: number;
	    quietFullscreen: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Config(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.intervalMin = source["intervalMin"];
	        this.activeStart = source["activeStart"];
	        this.activeEnd = source["activeEnd"];
	        this.dailyMax = source["dailyMax"];
	        this.quietFullscreen = source["quietFullscreen"];
	    }
	}

}

export namespace scoring {
	
	export class Result {
	    correct: boolean;
	    quality: number;
	    matched: string;
	    userInput: string;
	    normalized: string;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.correct = source["correct"];
	        this.quality = source["quality"];
	        this.matched = source["matched"];
	        this.userInput = source["userInput"];
	        this.normalized = source["normalized"];
	    }
	}

}

export namespace storage {
	
	export class Library {
	    id: number;
	    name: string;
	    isDefault: boolean;
	    wordCount: number;
	
	    static createFrom(source: any = {}) {
	        return new Library(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.isDefault = source["isDefault"];
	        this.wordCount = source["wordCount"];
	    }
	}
	export class PlanProgress {
	    planId: number;
	    totalWords: number;
	    dueWords: number;
	    reviewedWords: number;
	    masteredWords: number;
	
	    static createFrom(source: any = {}) {
	        return new PlanProgress(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.planId = source["planId"];
	        this.totalWords = source["totalWords"];
	        this.dueWords = source["dueWords"];
	        this.reviewedWords = source["reviewedWords"];
	        this.masteredWords = source["masteredWords"];
	    }
	}
	export class ReviewPlan {
	    id: number;
	    name: string;
	    config: scheduler.Config;
	    isDefault: boolean;
	    isActive: boolean;
	    libraryIds: number[];
	
	    static createFrom(source: any = {}) {
	        return new ReviewPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.config = this.convertValues(source["config"], scheduler.Config);
	        this.isDefault = source["isDefault"];
	        this.isActive = source["isActive"];
	        this.libraryIds = source["libraryIds"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ReviewPlanDetail {
	    plan: ReviewPlan;
	    progress: PlanProgress;
	
	    static createFrom(source: any = {}) {
	        return new ReviewPlanDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.plan = this.convertValues(source["plan"], ReviewPlan);
	        this.progress = this.convertValues(source["progress"], PlanProgress);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Stats {
	    totalWords: number;
	    dueWords: number;
	    mastered: number;
	
	    static createFrom(source: any = {}) {
	        return new Stats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalWords = source["totalWords"];
	        this.dueWords = source["dueWords"];
	        this.mastered = source["mastered"];
	    }
	}
	export class WordItem {
	    word: string;
	    accepted: string[];
	    pos: string;
	    detail: string;
	    dueAt: number;
	    repetitions: number;
	
	    static createFrom(source: any = {}) {
	        return new WordItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.word = source["word"];
	        this.accepted = source["accepted"];
	        this.pos = source["pos"];
	        this.detail = source["detail"];
	        this.dueAt = source["dueAt"];
	        this.repetitions = source["repetitions"];
	    }
	}

}

