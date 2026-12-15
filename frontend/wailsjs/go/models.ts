export namespace config {
	
	export class Character {
	    id: string;
	    name: string;
	    host: string;
	    port: number;
	    ssl: boolean;
	    username: string;
	    password: string;
	    startup_script: string;
	    log_sessions: boolean;
	    log_dir: string;
	    log_retain_days: number;
	    last_login: number;
	    disable_gmcp: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Character(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.port = source["port"];
	        this.ssl = source["ssl"];
	        this.username = source["username"];
	        this.password = source["password"];
	        this.startup_script = source["startup_script"];
	        this.log_sessions = source["log_sessions"];
	        this.log_dir = source["log_dir"];
	        this.log_retain_days = source["log_retain_days"];
	        this.last_login = source["last_login"];
	        this.disable_gmcp = source["disable_gmcp"];
	    }
	}
	export class Connection {
	    host: string;
	    port: number;
	    ssl: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Connection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.port = source["port"];
	        this.ssl = source["ssl"];
	    }
	}
	export class Settings {
	    default_host: string;
	    default_port: number;
	    scrollback_limit: number;
	    log_sessions: boolean;
	    log_dir: string;
	    log_retain_days: number;
	    font_family: string;
	    font_size: number;
	    startup_script: string;
	    bell_sound: string;
	    auto_enter_game: boolean;
	    disable_gmcp: boolean;
	    health_bars: string;
	
	    static createFrom(source: any = {}) {
	        return new Settings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.default_host = source["default_host"];
	        this.default_port = source["default_port"];
	        this.scrollback_limit = source["scrollback_limit"];
	        this.log_sessions = source["log_sessions"];
	        this.log_dir = source["log_dir"];
	        this.log_retain_days = source["log_retain_days"];
	        this.font_family = source["font_family"];
	        this.font_size = source["font_size"];
	        this.startup_script = source["startup_script"];
	        this.bell_sound = source["bell_sound"];
	        this.auto_enter_game = source["auto_enter_game"];
	        this.disable_gmcp = source["disable_gmcp"];
	        this.health_bars = source["health_bars"];
	    }
	}

}

