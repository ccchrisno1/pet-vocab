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

