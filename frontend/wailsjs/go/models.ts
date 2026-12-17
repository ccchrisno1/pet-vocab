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
	    Correct: boolean;
	    Quality: number;
	    Matched: string;
	    UserInput: string;
	    Normalized: string;
	
	    static createFrom(source: any = {}) {
	        return new Result(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Correct = source["Correct"];
	        this.Quality = source["Quality"];
	        this.Matched = source["Matched"];
	        this.UserInput = source["UserInput"];
	        this.Normalized = source["Normalized"];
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

}

